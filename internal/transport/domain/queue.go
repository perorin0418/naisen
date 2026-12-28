package domain

import "sync"

// Queue は上限なしの枠の列。Push は待たず、pump が順に Frames へ渡す。
type Queue struct {
	ch   chan *Frame   // 積んだ順に出てくる。Close のあとは、残りを渡してから閉じる
	done chan struct{} // Stop で閉じる（pump も止まる）
	once sync.Once

	mu     sync.Mutex
	queue  []*Frame
	closed bool
	wake   chan struct{}
}

// NewQueue は空の列を作る。
func NewQueue() *Queue {
	q := &Queue{ch: make(chan *Frame), done: make(chan struct{}), wake: make(chan struct{}, 1)}
	go q.pump()
	return q
}

// Frames は、積んだ枠が積んだ順に出てくるチャネル。
func (q *Queue) Frames() <-chan *Frame { return q.ch }

// Stopped は Stop されたら閉じる。
func (q *Queue) Stopped() <-chan struct{} { return q.done }

func (q *Queue) signal() {
	select {
	case q.wake <- struct{}{}:
	default:
	}
}

// Push は枠を列に積む。待たない。
func (q *Queue) Push(f *Frame) {
	q.mu.Lock()
	if q.closed {
		q.mu.Unlock()
		return
	}
	q.queue = append(q.queue, f)
	q.mu.Unlock()
	q.signal()
}

func (q *Queue) pump() {
	for {
		q.mu.Lock()
		if len(q.queue) == 0 {
			if q.closed {
				q.mu.Unlock()
				close(q.ch)
				return
			}
			q.mu.Unlock()
			select {
			case <-q.wake:
				continue
			case <-q.done:
				return
			}
		}
		f := q.queue[0]
		q.queue[0] = nil
		q.queue = q.queue[1:]
		q.mu.Unlock()
		select {
		case q.ch <- f:
		case <-q.done:
			return
		}
	}
}

// Close はこれ以上積まないことを示す。積んである枠を渡し終えたら Frames を閉じる。
func (q *Queue) Close() {
	q.mu.Lock()
	q.closed = true
	q.mu.Unlock()
	q.signal()
}

// Stop は受け取り側が使い終わったときに呼ぶ。
func (q *Queue) Stop() { q.once.Do(func() { close(q.done) }) }
