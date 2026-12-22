// Package app は、内線の手順（着信を待つ・かける・電話帳を引く・通話を始めて終える）。
package app

import (
	"context"
	"io"
	"os"
	"time"

	"github.com/perorin0418/naisen/internal/line/domain"
)

// Input は、端末からの入力行と Ctrl-C。
type Input struct {
	Lines     <-chan string // 標準入力を読まないときは nil
	Interrupt <-chan os.Signal
}

// Screen は電話の画面。
type Screen struct {
	Out   io.Writer
	Log   func(format string, a ...any) // 知らせ
	Error func(format string, a ...any) // 誤り
	Table func(rows [][]string)         // 表
}

// Network は、ほかの内線とつなぐ口。
type Network interface {
	Address(host string, n domain.Number) string
	// Listen は番号 n のポートで、着信を待ち受ける。
	Listen(bind string, n domain.Number) (Door, error)
	// Call は発信し、応答を待つ。ringing は、つながって応答を待ち始めたときに呼ばれる。
	// つながらなかったときは Unreachable を返す。
	Call(ctx context.Context, host string, n domain.Number, local domain.CallInfo, ringing func()) (io.ReadWriteCloser, *domain.CallInfo, error)
	// Lookup はホスト名の先頭の IP アドレスを返す。
	Lookup(ctx context.Context, host string) (ip string, ok bool)
	// Probe は内線に問い合わせて、その情報を返す（着信にはならない）。
	Probe(ctx context.Context, host string, n domain.Number) (*domain.CallInfo, error)
	// Discover はネットワークの内線を UDP で探す。
	Discover(ctx context.Context, wait time.Duration) []*domain.CallInfo
}

// Unreachable は、つながらなかった（接続か名前解決の失敗）ことを表す。
type Unreachable struct{ Err error }

func (e Unreachable) Error() string { return e.Err.Error() }
func (e Unreachable) Unwrap() error { return e.Err }

// Door は待ち受けのポート。
type Door interface {
	Accept() (Knock, error)
	// AnswerProbes は、UDP の問い合わせに info() で答え始める。できなければ何もしない。
	AnswerProbes(info func() domain.CallInfo)
	Close()
}

// Knock は、来たばかりの接続。Read で最初の枠を読む。
type Knock interface{ Read() (Incoming, error) }

// Incoming は、最初の枠を読み終えた着信か問い合わせ。
type Incoming interface {
	Info() *domain.CallInfo
	ReplyInfo(local domain.CallInfo) // 問い合わせに答えて切る
	RejectBusy()                     // 話し中と断って切る
	Reject(why string)               // 断って切る
	// Watch は、発信側が切ったら閉じる gone を返す。stop は見張りをやめ、それまでに切られたかを返す。
	Watch() (gone <-chan struct{}, stop func() bool)
	Welcome(local domain.CallInfo) (io.ReadWriteCloser, error) // 受ける
	Close()
}
