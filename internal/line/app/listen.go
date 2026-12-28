package app

import (
	"errors"
	"fmt"
	"io"
	"sync"
	"time"

	"github.com/perorin0418/naisen/internal/line/domain"
)

// ListenOptions は待ち受けの指定。
type ListenOptions struct {
	Bind   string // --bind か NAISEN_BIND（空なら既定）
	Number int    // --number（0 なら空いている最小の番号）
	Once   bool
	Auto   bool
}

// Check は、番号の範囲と、端末があるか（--auto でないとき）を確かめる。
func (o *ListenOptions) Check(terminal func() bool) error {
	if o.Number != 0 && !domain.Number(o.Number).Valid() {
		return fmt.Errorf("番号は %d〜%d です", domain.MinNumber, domain.MaxNumber)
	}
	if !o.Auto && !terminal() {
		return errors.New("着信を受けるかどうかを答えるため、端末から起動してください（自動で取るなら --auto）")
	}
	return nil
}

// waitingLine は、待ち受けの内線。着信と問い合わせは、別々のゴルーチンから来る。
type waitingLine struct {
	mu sync.Mutex
	domain.Line
}

func (w *waitingLine) do(f func(l *domain.Line)) {
	w.mu.Lock()
	defer w.mu.Unlock()
	f(&w.Line)
}

func (w *waitingLine) busy() (b bool) {
	w.do(func(l *domain.Line) { b = l.Busy() })
	return b
}

// Listen は内線を起動して着信を待つ。終了コードを返す。
func (p *Phone) Listen(o ListenOptions) int {
	mode := domain.AnswerMode(o.Auto)
	bind := domain.BindAddress(o.Bind, mode, p.InContainer)
	n, door, release, err := p.claimWaiting(bind, domain.Number(o.Number))
	if err != nil {
		p.Screen.Error("%v", err)
		return 1
	}
	defer door.Close()
	defer release()
	p.Local.Number = n
	p.Local.Auto = o.Auto
	p.Local.Limits = p.Judge.Grant()
	line := &waitingLine{Line: domain.Line{Number: n, Mode: mode, Once: o.Once}}

	// ネットワークの内線の一覧（naisen list）の問い合わせに、TCP と同じアドレス・ポートの UDP で答える
	door.AnswerProbes(func() domain.CallInfo {
		h := p.Local
		h.Busy = line.busy()
		return h
	})
	// 着信は、下で待っているときだけ受け取る。通話中（や返事を待っている間）に来た着信は話し中で断る。
	// 問い合わせ（電話帳）には、いつでも答える。
	calls := make(chan Incoming)
	go p.receive(door, line, calls)
	p.In = p.OpenInput()

	p.announce(bind, line)
	for {
		select {
		case <-p.In.Interrupt:
			fmt.Fprintln(p.Screen.Out)
			return 0
		case _, ok := <-p.In.Lines:
			if !ok {
				return 0
			}
		case inc := <-calls:
			line.do(func(l *domain.Line) { l.Ring() })
			conn, err := p.answer(inc, mode)
			if err != nil {
				p.Screen.Log("%v", err)
			} else {
				line.do(func(l *domain.Line) { l.Answer() })
				p.talk(conn, *inc.Info(), false)
			}
			line.do(func(l *domain.Line) { l.Release() })
			if line.State() == domain.Closed {
				return 0
			}
		}
		p.Screen.Log("番号 %d で着信を待っています（終わるには Ctrl-C）", n)
	}
}

// receive は来た接続を読み、問い合わせに答え、着信を calls に渡す。受け取られなければ話し中で断る。
func (p *Phone) receive(door Door, line *waitingLine, calls chan<- Incoming) {
	for {
		k, err := door.Accept()
		if err != nil {
			return
		}
		go func() {
			inc, err := k.Read()
			if err != nil {
				return
			}
			if inc.Info().Probe {
				h := p.Local
				h.Busy = line.busy()
				inc.ReplyInfo(h)
				return
			}
			select {
			case calls <- inc:
			default:
				inc.RejectBusy()
			}
		}()
	}
}

func (p *Phone) announce(bind string, line *waitingLine) {
	n := line.Number
	p.Screen.Log("あなたの番号は %d です（%s で待っています。終わるには Ctrl-C）", n, p.Net.Address(bind, n))
	if line.Mode == domain.ByAuto {
		for _, notice := range p.auto().Announce() {
			p.Screen.Log("%s", notice)
		}
	} else {
		p.Screen.Log("koya の中から naisen call %d でかけられます", n)
	}
	p.announceLimits()
}

func (p *Phone) auto() domain.AutoAnswer {
	return domain.AutoAnswer{Number: p.Local.Number, InContainer: p.InContainer}
}

// claimWaiting は待ち受ける番号を決める: 待ち受けのポートと、番号の確保の両方ができる番号。want が 0 なら最小の番号。
func (p *Phone) claimWaiting(bind string, want domain.Number) (domain.Number, Door, func(), error) {
	lo, hi := domain.MinNumber, domain.MaxNumber
	if want != 0 {
		lo, hi = want, want
	}
	var lastErr error
	for n := lo; n <= hi; n++ {
		door, err := p.Net.Listen(bind, n)
		if err != nil {
			lastErr = fmt.Errorf("番号 %d（ポート %d）で待ち受けられません: %v", n, n.Port(), err)
			continue
		}
		release, err := p.Reservation.Reserve(n)
		if err != nil {
			door.Close()
			lastErr = err
			continue
		}
		return n, door, release, nil
	}
	if want == 0 {
		return 0, nil, nil, fmt.Errorf("空いている番号がありません（%d〜%d）: %v", domain.MinNumber, domain.MaxNumber, lastErr)
	}
	return 0, nil, nil, lastErr
}

// answer は着信に出て、受けるかを決める。受けたときだけ接続を返す。
func (p *Phone) answer(inc Incoming, mode domain.AnswerMode) (io.ReadWriteCloser, error) {
	h := inc.Info()
	if err := domain.Version.CheckCaller(h.Version); err != nil {
		inc.Reject(err.Error())
		return nil, err
	}
	gone, stop := inc.Watch()
	why := ""
	if mode == domain.ByAuto {
		p.Screen.Log("%s", p.auto().Accepted(h))
	} else {
		why = p.ask(h, gone)
	}
	if stop() {
		inc.Close()
		return nil, errors.New("相手が切りました")
	}
	if why != "" {
		inc.Reject(why)
		return nil, errors.New(why)
	}
	return inc.Welcome(p.Local)
}

// ask は着信を受けるかを画面でたずねる。受けないときは、その理由を返す（発信側に表示される）。
func (p *Phone) ask(h *domain.CallInfo, gone <-chan struct{}) (why string) {
	out := p.Screen.Out
	fmt.Fprintf(out, "\n着信: %s@%s（番号 %d、%s", h.User, h.Host, h.Number, h.OS)
	if h.Profile != "" {
		fmt.Fprintf(out, "、koya プロファイル %s", h.Profile)
	}
	fmt.Fprintf(out, "）\n  作業ディレクトリ: %s\n  確認コード: %s（発信側の画面と同じか確かめてください）\n", h.Cwd, h.Code)
	if h.Limits != nil {
		fmt.Fprintf(out, "  こちらが相手でできること: %s\n", h.Limits.Describe())
	}
	if p.Judge.Limited() {
		fmt.Fprintf(out, "受けると、相手はこのマシンで %s の権限で、次のことができます: %s\n", p.Local.User, p.Local.Limits.Describe())
	} else {
		fmt.Fprintf(out, "受けると、相手はこのマシンで %s の権限でコマンドを実行し、ファイルを読み書きできます。\n", p.Local.User)
	}
	fmt.Fprint(out, "受けますか？ [y/N]: ")
	timer := time.NewTimer(domain.RingTimeout)
	defer timer.Stop()
	for {
		select {
		case line, ok := <-p.In.Lines:
			if !ok {
				return domain.Declined
			}
			switch domain.ParseAnswer(line) {
			case domain.Accept:
				return ""
			case domain.Decline:
				return domain.Declined
			}
			fmt.Fprint(out, "y か n で答えてください [y/N]: ")
		case <-timer.C:
			fmt.Fprintln(out)
			return domain.NoResponse
		case <-gone:
			fmt.Fprintln(out)
			return domain.Declined // 相手には届かない（切れている）
		case <-p.In.Interrupt:
			fmt.Fprintln(out)
			return domain.Declined
		}
	}
}
