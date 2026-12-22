package app

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/perorin0418/naisen/internal/line/domain"
)

// Target はかける先。
type Target struct {
	number domain.Number
	host   string
}

// ParseTarget は「番号」「番号@ホスト」「@ホスト」を読む。
func ParseTarget(s string) (Target, error) {
	n, host, err := domain.ParseTarget(s)
	return Target{n, host}, err
}

type callResult struct {
	conn   io.ReadWriteCloser
	remote *domain.CallInfo
	err    error
}

// Call は電話をかけ、通話が終わるまで続ける。hostEnv は環境変数 NAISEN_HOST の値。終了コードを返す。
func (p *Phone) Call(t Target, hostEnv string) int {
	out := domain.NewOutgoingCall(t.number, t.host, hostEnv, p.InContainer)
	defer out.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	p.In = p.OpenInput()

	// 番号を省いたら、待っている内線を探す
	if out.Number == 0 {
		d := domain.NewDirectory(phonebook(ctx, p.Net, out.Hosts), nil)
		if len(d.Entries) == 0 {
			p.Screen.Error("待っている内線が見つかりません（ホストで naisen を起動しているか確かめてください）")
			return 1
		}
		if free, ok := out.Pick(d); !ok {
			p.Screen.Table(d.Rows())
			if len(free) == 0 {
				p.Screen.Error("空いている内線がありません")
			} else {
				p.Screen.Error("かける先を指定してください（例: naisen call %s）", free[0].Target())
			}
			return 1
		}
	}

	// 自分の番号（このマシンで単発コマンドや gui から選ぶためのもの）
	me, release, err := p.claimCaller()
	if err != nil {
		p.Screen.Error("%v", err)
		return 1
	}
	defer release()
	p.Local.Number = me
	p.Local.Code = domain.NewConfirmCode(rand.Reader)
	p.Local.Limits = p.Judge.Grant()
	p.announceLimits()

	resCh := make(chan callResult, 1)
	go func() { resCh <- p.dial(ctx, out) }()
	var r callResult
	select {
	case r = <-resCh:
	case <-p.In.Interrupt:
		cancel()
		<-resCh
		fmt.Fprintln(p.Screen.Out)
		p.Screen.Error("発信をやめました")
		return 1
	}
	if r.err != nil {
		p.Screen.Error("%v", r.err)
		return 1
	}
	out.Connected()
	r.remote.Number = out.Number
	p.talk(r.conn, *r.remote, true)
	return 0
}

// dial はホストの候補を順に試す。つながらなければ次へ進み、断られたら進まない。
func (p *Phone) dial(ctx context.Context, out *domain.OutgoingCall) callResult {
	var errs []string
	for _, h := range out.Hosts {
		a := p.Net.Address(h, out.Number)
		conn, remote, err := p.Net.Call(ctx, h, out.Number, p.Local, func() {
			p.Screen.Log("番号 %d（%s）にかけています… 確認コード %s（相手の画面に同じコードが出ます。やめるには Ctrl-C）", out.Number, a, p.Local.Code)
		})
		var un Unreachable
		if errors.As(err, &un) {
			errs = append(errs, fmt.Sprintf("%s: %v", a, err))
			continue
		}
		return callResult{conn, remote, err}
	}
	return callResult{err: fmt.Errorf("番号 %d につながりません（その番号の naisen が起動しているか、naisen list で確かめてください）\n  %s", out.Number, strings.Join(errs, "\n  "))}
}

// claimCaller は発信する電話の番号を決める（このマシンで空いている最小の番号）。
func (p *Phone) claimCaller() (domain.Number, func(), error) {
	for n := domain.MinNumber; n <= domain.MaxNumber; n++ {
		if release, err := p.Reservation.Reserve(n); err == nil {
			return n, release, nil
		}
	}
	return 0, nil, fmt.Errorf("空いている番号がありません（%d〜%d）", domain.MinNumber, domain.MaxNumber)
}
