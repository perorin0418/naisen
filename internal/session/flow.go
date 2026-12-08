package session

import (
	"sync"

	"github.com/perorin0418/naisen/internal/proto"
)

// 流量制御
//
// 相手から届くフレームは、通話に1つの受信の処理（Session.Run）が読み、依頼ごとの stream に渡す。
// 受信の処理が1つの依頼のために待つと、ほかの依頼（逆向きも含む）のフレームも読めなくなるので、
// 受信の処理は決して待たない。
//   - stream は届いたフレームを上限なしの列に積み、別のゴルーチン（pump）が順に ch へ渡す。
//   - 列が大きくなりすぎないよう、データのフレームは、受け手が「処理した」と返した量（TWindow）の分しか送らない
//     （送り手は依頼ごとに proto.Window バイトの枠を持って始め、送った分だけ減り、TWindow で増える）。
//   - 受け手は、データを書き終えた（コマンドの標準入力に渡した、ファイルに書いた、依頼した側に渡した）ところで ack する。
//     書き先が遅ければ ack も遅れ、送り手はその依頼だけ待つ。
//
// 依頼した側（単発コマンド・対話プロンプト）と ServeClient の間も、同じ枠で送る（client.go）。
// ServeClient が依頼した側からのフレームを読み続けられるようにして、取り消しがデータの後ろで止まらないようにするため。

// fifo は上限なしのフレームの列。push は待たず、pump が順に ch へ渡す。
type fifo struct {
	ch   chan *proto.Frame // 積んだ順に出てくる。close のあとは、残りを渡してから閉じる
	done chan struct{}     // stop で閉じる（pump も止まる）
	once sync.Once

	mu     sync.Mutex
	queue  []*proto.Frame
	closed bool
	wake   chan struct{}
}

func newFifo() *fifo {
	q := &fifo{ch: make(chan *proto.Frame), done: make(chan struct{}), wake: make(chan struct{}, 1)}
	go q.pump()
	return q
}

func (q *fifo) signal() {
	select {
	case q.wake <- struct{}{}:
	default:
	}
}

// push はフレームを列に積む。待たない。
func (q *fifo) push(f *proto.Frame) {
	q.mu.Lock()
	if q.closed {
		q.mu.Unlock()
		return
	}
	q.queue = append(q.queue, f)
	q.mu.Unlock()
	q.signal()
}

func (q *fifo) pump() {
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

// close はこれ以上積まないことを示す。積んであるフレームを渡し終えたら ch を閉じる。
func (q *fifo) close() {
	q.mu.Lock()
	q.closed = true
	q.mu.Unlock()
	q.signal()
}

// stop は受け取り側が使い終わったときに呼ぶ。
func (q *fifo) stop() { q.once.Do(func() { close(q.done) }) }

// stream は1つの依頼（自分が出したもの・相手から来たもの）。ch に届いたフレームが届いた順に出てくる。
type stream struct {
	*fifo
	id  uint32
	out *proto.Credit // 相手に送ってよい残りの量
	in  *proto.Acker  // 相手から届いたデータを処理した量を返す
}

func (s *Session) newStream(id uint32) *stream {
	return &stream{fifo: newFifo(), id: id, out: proto.NewCredit(proto.Window), in: &proto.Acker{C: s.peer, ID: id}}
}

// close は通話が終わったときに呼ぶ。積んであるフレームを渡し終えたら ch を閉じる。
func (st *stream) close() {
	st.fifo.close()
	st.out.Abort()
}

// finish は受け取り側が使い終わったときに呼ぶ。
func (st *stream) finish() {
	st.stop()
	st.out.Abort()
}

// writer は、書かれたデータを種類 typ のデータのフレームとして、相手の枠の範囲で送る io.Writer を返す。
func (s *Session) writer(st *stream, typ string) *proto.DataWriter {
	return &proto.DataWriter{C: s.peer, Type: typ, ID: st.id, Credit: st.out}
}
