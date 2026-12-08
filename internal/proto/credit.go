package proto

import (
	"errors"
	"sync"
)

// ErrCanceled は、取り消された依頼でデータを送ろうとしたときなどのエラー。
var ErrCanceled = errors.New("取り消しました")

// Credit は流量制御の枠（相手に送ってよい残りの量）。送る側が Take で取り、相手の TWindow で Grant する。
type Credit struct {
	mu      sync.Mutex
	win     int
	wake    chan struct{}
	aborted chan struct{}
	once    sync.Once
}

// NewCredit は n バイトの枠を作る。
func NewCredit(n int) *Credit {
	return &Credit{win: n, wake: make(chan struct{}, 1), aborted: make(chan struct{})}
}

// Take は最大 max バイトの枠を取る。枠がなければ、増えるか Abort されるまで待つ。
func (c *Credit) Take(max int) (int, error) {
	for {
		select {
		case <-c.aborted:
			return 0, ErrCanceled
		default:
		}
		c.mu.Lock()
		if c.win > 0 {
			n := min(c.win, max)
			c.win -= n
			c.mu.Unlock()
			return n, nil
		}
		c.mu.Unlock()
		select {
		case <-c.wake:
		case <-c.aborted:
			return 0, ErrCanceled
		}
	}
}

// Grant は枠を n バイト増やす。
func (c *Credit) Grant(n int) {
	if n <= 0 {
		return
	}
	c.mu.Lock()
	c.win += n
	c.mu.Unlock()
	select {
	case c.wake <- struct{}{}:
	default:
	}
}

// Abort は枠を待っている処理を止め、以後の Take を失敗させる。
func (c *Credit) Abort() { c.once.Do(func() { close(c.aborted) }) }

// Done は Abort されたら閉じる。
func (c *Credit) Done() <-chan struct{} { return c.aborted }

// Acker は、受け取って処理した量をためて、ある程度たまったら TWindow で相手に返す。
type Acker struct {
	C  *Conn
	ID uint32

	mu sync.Mutex
	n  int
}

// Ack は n バイト処理したことを記録する。
func (a *Acker) Ack(n int) {
	if n <= 0 {
		return
	}
	a.mu.Lock()
	a.n += n
	send := 0
	if a.n >= Window/4 {
		send, a.n = a.n, 0
	}
	a.mu.Unlock()
	if send > 0 {
		_ = a.C.Write(&Frame{Type: TWindow, ID: a.ID, Win: send})
	}
}
