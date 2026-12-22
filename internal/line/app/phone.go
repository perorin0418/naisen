package app

import (
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/perorin0418/naisen/internal/line/domain"
	permission "github.com/perorin0418/naisen/internal/permission/app"
)

// Channel は、通話の通信路。
type Channel interface {
	Run()
	Hangup()
	Done() <-chan struct{}
}

// Phone は1つの電話（待ち受けの内線か、発信の内線）が使うもの。
type Phone struct {
	In *Input
	// OpenInput は、Ctrl-C と入力行を受け取り始める。待ち受けの内線は番号を確保してから、発信の内線は始めに呼ぶ。
	OpenInput   func() *Input
	Screen      *Screen
	Net         Network
	Reservation domain.NumberReservation
	Judge       *permission.Judge
	Local       domain.CallInfo // この側の情報（番号などは、決まってから入れる）
	InContainer bool
	// WorkDir は、今の作業ディレクトリを返す。相手からの依頼の基準なので、通話の始まりごとに決める。
	WorkDir func() string
	// Connect は、受けた（受けられた）通話の接続の上に通信路を作る。
	// publish は、通話を単発コマンド（status・hangup など）に見せる。call に通信路が入ってから呼ぶ。
	Connect func(conn io.ReadWriteCloser, call *OnCall) (ch Channel, publish func())
	// Disconnect は、通話が終わったときに呼ばれる。
	Disconnect func()
	// Prompt は、端末があるときに、通話が終わるか、切ると入力されるまで対話プロンプトを続ける。
	Prompt func(call *OnCall)
}

// OnCall は通話中の電話の状態。
type OnCall struct {
	domain.Call
	Local, Remote domain.CallInfo
	Caller        bool   // 発信した側か
	WorkDir       string // 相手からの依頼の基準にする、この側の作業ディレクトリ

	Judge   *permission.Judge // 相手に許すこと
	channel Channel
}

// Done は通話が終わると閉じる。
func (c *OnCall) Done() <-chan struct{} { return c.channel.Done() }

// Hangup は電話を切る。
func (c *OnCall) Hangup() { c.channel.Hangup() }

// Peer は通話の相手（user@host）。
func (c *OnCall) Peer() string { return c.Remote.User + "@" + c.Remote.Host }

// Status は通話の状態を文で返す。
func (c *OnCall) Status() string {
	r := c.Remote
	var b strings.Builder
	fmt.Fprintf(&b, "番号 %d: 通話中（%s から、%s 経過）\n", c.Local.Number, c.Started.Format("15:04:05"), time.Since(c.Started).Round(time.Second))
	fmt.Fprintf(&b, "  相手: %s@%s（番号 %d、%s）", r.User, r.Host, r.Number, r.OS)
	if r.Profile != "" {
		fmt.Fprintf(&b, " koya プロファイル %s", r.Profile)
	}
	fmt.Fprintf(&b, "\n  相手の作業ディレクトリ: %s\n", r.Cwd)
	fmt.Fprintf(&b, "  自分の作業ディレクトリ: %s\n", c.WorkDir)
	fmt.Fprintf(&b, "  相手がこちらでできること: %s\n", c.Judge.Grant().Describe())
	fmt.Fprintf(&b, "  こちらが相手でできること: %s", r.Limits.Describe())
	return b.String()
}

// announceLimits は、限っているときに、相手に許すことを画面に出す。
func (p *Phone) announceLimits() {
	if p.Judge.Limited() {
		p.Screen.Log("相手がこちらでできること: %s", p.Local.Limits.Describe())
	}
}

// talk は通話を始め、終わるまで対話プロンプト（または待機）を続ける。
func (p *Phone) talk(conn io.ReadWriteCloser, remote domain.CallInfo, caller bool) {
	call := &OnCall{Local: p.Local, Remote: remote, Caller: caller, WorkDir: p.WorkDir(), Judge: p.Judge}
	call.Started = time.Now()
	channel, publish := p.Connect(conn, call)
	call.channel = channel
	publish()
	defer p.Disconnect()
	go call.channel.Run()
	p.Screen.Log("番号 %d と通話を始めました（相手: %s@%s、作業ディレクトリ %s）", remote.Number, remote.User, remote.Host, remote.Cwd)
	if remote.Limits != nil {
		p.Screen.Log("こちらが相手でできること: %s", remote.Limits.Describe())
	}
	if p.In.Lines != nil {
		p.Screen.Log("help で使い方を表示します。別の端末からも naisen run・send・get・gui が使えます")
		p.Prompt(call)
	} else {
		p.Screen.Log("別の端末から naisen run・send・get・gui が使えます。切るには naisen hangup か Ctrl-C")
		select {
		case <-call.Done():
		case <-p.In.Interrupt:
			call.Hangup()
		}
	}
	<-call.Done()
	p.Screen.Log("%s", call.Reason())
}
