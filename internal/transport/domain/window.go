package domain

import (
	"errors"
	"sync"
)

// WindowSize は1つの流れの1つの向きで、受け手の返事を待たずに送ってよいデータの量（バイト）。
// 流れの始まりに、両方の向きでこの量を持つ。データの枠の中身だけを数え、それ以外の枠は数えない。
// 受け手は処理した量を KindWindowAck で返す。
// 受け手が遅い流れがあっても、ほかの流れの枠の受け取りが止まらないようにするためのもの。
const WindowSize = 1 << 20

// ErrCanceled は、取り消された流れでデータを送ろうとしたときなどのエラー。
var ErrCanceled = errors.New("取り消しました")

// Window は流量（相手に送ってよい残りの量）。送る側が Take で取り、相手の返事で Grant する。
type Window struct {
	mu      sync.Mutex
	win     int
	wake    chan struct{}
	aborted chan struct{}
	once    sync.Once
}

// NewWindow は WindowSize バイトの空きを持つ流量を作る。
func NewWindow() *Window {
	return &Window{win: WindowSize, wake: make(chan struct{}, 1), aborted: make(chan struct{})}
}

// Take は最大 max バイトの空きを取る。空きがなければ、増えるか Abort されるまで待つ。
func (w *Window) Take(max int) (int, error) {
	for {
		select {
		case <-w.aborted:
			return 0, ErrCanceled
		default:
		}
		w.mu.Lock()
		if w.win > 0 {
			n := min(w.win, max)
			w.win -= n
			w.mu.Unlock()
			return n, nil
		}
		w.mu.Unlock()
		select {
		case <-w.wake:
		case <-w.aborted:
			return 0, ErrCanceled
		}
	}
}

// Grant は空きを n バイト増やす。
func (w *Window) Grant(n int) {
	if n <= 0 {
		return
	}
	w.mu.Lock()
	w.win += n
	w.mu.Unlock()
	select {
	case w.wake <- struct{}{}:
	default:
	}
}

// Abort は空きを待っている処理を止め、以後の Take を失敗させる。
func (w *Window) Abort() { w.once.Do(func() { close(w.aborted) }) }

// Done は Abort されたら閉じる。
func (w *Window) Done() <-chan struct{} { return w.aborted }

// Acker は、受け取って処理した量をためて、流量の4分の1以上たまったら相手に返す。
type Acker struct {
	send func(*Frame) error
	id   StreamID

	mu sync.Mutex
	n  int
}

// NewAcker は、番号 id の流れで処理した量を send で返す Acker を作る。
func NewAcker(id StreamID, send func(*Frame) error) *Acker { return &Acker{send: send, id: id} }

// Ack は n バイト処理したことを記録する。
func (a *Acker) Ack(n int) {
	if n <= 0 {
		return
	}
	a.mu.Lock()
	a.n += n
	send := 0
	if a.n >= WindowSize/4 {
		send, a.n = a.n, 0
	}
	a.mu.Unlock()
	if send > 0 {
		_ = a.send(&Frame{Type: KindWindowAck, ID: a.id, Win: send})
	}
}

// DataWriter は書かれたデータを、種類 kind の枠に分けて、流量の範囲で送る io.Writer。
type DataWriter struct {
	send   func(*Frame) error
	kind   string
	id     StreamID
	window *Window
}

func (w *DataWriter) Write(p []byte) (int, error) {
	n := 0
	for len(p) > 0 {
		k, err := w.window.Take(min(len(p), ChunkSize))
		if err != nil {
			return n, err
		}
		d := make([]byte, k)
		copy(d, p[:k])
		if err := w.send(&Frame{Type: w.kind, ID: w.id, Data: d}); err != nil {
			return n, err
		}
		n += k
		p = p[k:]
	}
	return n, nil
}
