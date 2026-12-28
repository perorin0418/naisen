package infra

import (
	"errors"
	"io"

	"github.com/perorin0418/naisen/internal/transport/domain"
)

// Request は、制御ソケット（または対話プロンプトのパイプ）につないできた単発コマンドの依頼1つ。
type Request struct {
	c    io.ReadWriteCloser
	fc   *Conn
	open *domain.Frame
}

// ReadRequest は接続 c から依頼の始まりを読む。依頼でなければ接続を閉じてエラーを返す。
func ReadRequest(c io.ReadWriteCloser) (*Request, error) {
	fc := NewConn(c)
	f, err := fc.Read()
	if err != nil {
		c.Close()
		return nil, err
	}
	if f.Type != domain.KindOpen {
		c.Close()
		return nil, errors.New("依頼ではありません")
	}
	return &Request{c: c, fc: fc, open: f}, nil
}

// Op は依頼の種類。
func (r *Request) Op() string { return r.open.Op }

// Reply は中継せずに結果を返し、接続を閉じる。
func (r *Request) Reply(msg, errText string) {
	defer r.fc.Close()
	r.reply(msg, errText)
}

// reply はすぐに結果を返す。依頼した側が続けて書いてきても詰まらないように、読み捨てながら返す
// （net.Pipe はバッファーを持たないので、互いに書き込むと止まる）。
func (r *Request) reply(msg, errText string) {
	go func() { _, _ = io.Copy(io.Discard, r.c) }()
	_ = r.fc.Write(&domain.Frame{Type: domain.KindResult, Msg: msg, Err: errText})
}

// Relay は単発コマンドの依頼 r を、相手との流れにそのまま中継する。結果を返すと戻る。
//
// 依頼した側との間も同じ流量で送る。依頼した側からの枠を読み続けられるようにして、
// 取り消しがデータの後ろで止まらないようにするため。
func (m *Mux) Relay(r *Request) {
	fc := r.fc
	defer fc.Close()
	if _, ok := m.handlers[r.open.Op]; !ok {
		r.reply("", unknownOp(r.open.Op))
		return
	}
	id, flow, err := m.start()
	if err != nil {
		r.reply("", err.Error())
		return
	}
	defer m.finish(id, flow)
	if err := flow.Send(r.open); err != nil {
		r.reply("", "相手に送れません: "+err.Error())
		return
	}

	finished := make(chan struct{})
	// 依頼した側 → 相手。依頼した側からの枠は待たずに読み続け（取り消しを止めないため）、
	// データは列に積んで、別のゴルーチンが相手の流量の範囲で送る。依頼した側は WindowSize の空きで始め、
	// 相手に送り終えた分を返す。
	up := domain.NewQueue()
	defer up.Stop()
	go func() {
		defer up.Close()
		for {
			g, err := fc.Read()
			if err != nil {
				select {
				case <-finished:
				default:
					// 依頼した側が途中でいなくなったので取り消す
					flow.StopSending()
					_ = flow.Send(&domain.Frame{Type: domain.KindCancel})
				}
				return
			}
			switch {
			case g.Type == domain.KindCancel:
				flow.StopSending() // 流量の空きを待っているデータは捨てる
				_ = flow.Send(&domain.Frame{Type: domain.KindCancel})
			case g.FromRequester():
				up.Push(g)
			}
		}
	}()
	go func() {
		toClient := domain.NewAcker(0, fc.Write)
		for {
			var g *domain.Frame
			select {
			case g = <-up.Frames():
			case <-up.Stopped():
				return
			}
			if g == nil {
				return // 依頼した側との接続が終わった
			}
			if g.IsData() {
				_, _ = flow.Writer(g.Type).Write(g.Data) // 相手が受け取れなくなった（流れが終わった・取り消した）ら捨てる
				toClient.Ack(len(g.Data))
			} else {
				_ = flow.Send(&domain.Frame{Type: g.Type})
			}
		}
	}()
	// 相手 → 依頼した側
	for {
		g, ok := <-flow.Frames()
		if !ok {
			_ = fc.Write(&domain.Frame{Type: domain.KindResult, Err: m.ending.Reason()})
			break
		}
		g.ID = 0
		if err := fc.Write(g); err != nil {
			_ = flow.Send(&domain.Frame{Type: domain.KindCancel})
			break
		}
		if g.IsData() {
			flow.Ack(len(g.Data)) // 依頼した側に渡し終えた
		}
		if g.Type == domain.KindResult {
			break
		}
	}
	close(finished)
}
