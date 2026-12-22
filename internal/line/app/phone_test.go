package app

import (
	"io"
	"slices"
	"testing"

	"github.com/perorin0418/naisen/internal/line/domain"
)

// endedChannel は、始まってすぐに終わった通信路。
type endedChannel chan struct{}

func (endedChannel) Run()                    {}
func (endedChannel) Hangup()                 {}
func (c endedChannel) Done() <-chan struct{} { return c }

// 通話を単発コマンドに見せるのは、通信路が入ってから。先に見せると、
// 通話の始まりに status・hangup が届いたときに、電話のプロセスごと落ちる。
func TestCallIsPublishedWithChannel(t *testing.T) {
	ch := make(endedChannel)
	close(ch)
	published := false
	p := &Phone{
		In:     &Input{},
		Screen: &Screen{Out: io.Discard, Log: func(string, ...any) {}},
		Connect: func(_ io.ReadWriteCloser, call *OnCall) (Channel, func()) {
			return ch, func() {
				published = true
				<-call.Done() // status が見る
				call.Hangup() // hangup が呼ぶ
			}
		},
		Disconnect: func() {},
		WorkDir:    func() string { return "" },
	}
	p.talk(nil, domain.CallInfo{}, true)
	if !published {
		t.Fatal("通話が見せられていない")
	}
}

// 相手からの依頼の基準のディレクトリは、通話が始まるたびに決める（待っている間に名前が変わっても使える）。
func TestWorkDirIsTakenForEachCall(t *testing.T) {
	ch := make(endedChannel)
	close(ch)
	dir, got := "", []string{}
	p := &Phone{
		In:         &Input{},
		Screen:     &Screen{Out: io.Discard, Log: func(string, ...any) {}},
		WorkDir:    func() string { return dir },
		Disconnect: func() {},
		Connect: func(_ io.ReadWriteCloser, call *OnCall) (Channel, func()) {
			got = append(got, call.WorkDir)
			return ch, func() {}
		},
	}
	for _, dir = range []string{"/before", "/after"} {
		p.talk(nil, domain.CallInfo{}, false)
	}
	if !slices.Equal(got, []string{"/before", "/after"}) {
		t.Fatalf("作業ディレクトリ: %v", got)
	}
}
