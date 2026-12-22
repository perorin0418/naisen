package domain

import "io"

// StreamID は流れの番号。発信した内線の側が始める流れは 1 から奇数、着信した内線の側が始める流れは 2 から偶数なので、
// 番号を見ればどちらが始めた流れか分かり、両側が同時に始めてもぶつからない。
type StreamID uint32

// FirstStreamID は、この側が始める最初の流れの番号。caller は発信した内線の側か。
func FirstStreamID(caller bool) StreamID {
	if caller {
		return 1
	}
	return 2
}

// Next は、同じ側が次に始める流れの番号。
func (id StreamID) Next() StreamID { return id + 2 }

// StartedBy は、発信した内線の側（caller が false なら着信した側）が始めた流れかを返す。
func (id StreamID) StartedBy(caller bool) bool { return (id%2 == 1) == caller }

// StreamFlow は、通信路の流れ1つの始まりから終わりまで。
//
// 相手から届く枠は、通話に1つの受信の処理が読み、流れごとの StreamFlow に渡す（Receive）。
// 受信の処理が1つの流れのために待つと、ほかの流れ（逆向きも含む）の枠も読めなくなるので、Receive は決して待たない。
//   - 届いた枠を上限なしの列に積み、別のゴルーチンが順に Frames へ渡す。
//   - 列が大きくなりすぎないよう、データの枠は、受け手が「処理した」と返した量の分しか送らない
//     （送り手は流れごとに WindowSize バイトの空きを持って始め、送った分だけ減り、返事で増える）。
//   - 受け手は、データを書き終えた（コマンドの標準入力に渡した、ファイルに書いた、流れを始めた側に渡した）ところで Ack する。
//     書き先が遅ければ Ack も遅れ、送り手はその流れだけ待つ。
type StreamFlow struct {
	id    StreamID
	send  func(*Frame) error
	queue *Queue
	out   *Window // 相手に送ってよい残りの量
	in    *Acker  // 相手から届いたデータを処理した量を返す
}

// NewStreamFlow は番号 id の流れを始める。send は相手に枠を1つ送る関数。
func NewStreamFlow(id StreamID, send func(*Frame) error) *StreamFlow {
	return &StreamFlow{id: id, send: send, queue: NewQueue(), out: NewWindow(), in: NewAcker(id, send)}
}

// Receive は相手から届いた枠を受け取る。待たない。
func (s *StreamFlow) Receive(f *Frame) {
	switch f.Type {
	case KindWindowAck:
		s.out.Grant(f.Win)
		return
	case KindCancel:
		s.out.Abort() // 流量の空きを待っている処理を、すぐに止める
	}
	s.queue.Push(f)
}

// Frames は、届いた枠が届いた順に出てくるチャネル。接続が終わると、残りを渡してから閉じる。
func (s *StreamFlow) Frames() <-chan *Frame { return s.queue.Frames() }

// Ack は、届いたデータを n バイト処理したことを記録する。
func (s *StreamFlow) Ack(n int) { s.in.Ack(n) }

// Send は相手に、この流れの枠を送る。
func (s *StreamFlow) Send(f *Frame) error {
	f.ID = s.id
	return s.send(f)
}

// Writer は、書かれたデータを種類 kind のデータの枠として、流量の範囲で送る io.Writer を返す。
func (s *StreamFlow) Writer(kind string) io.Writer {
	return &DataWriter{send: s.send, kind: kind, id: s.id, window: s.out}
}

// StopSending は、これ以上データを送らないようにし、流量の空きを待っているデータを捨てる。
func (s *StreamFlow) StopSending() { s.out.Abort() }

// Lost は接続が終わったときに呼ぶ。積んである枠を渡し終えたら Frames を閉じる。
func (s *StreamFlow) Lost() {
	s.queue.Close()
	s.out.Abort()
}

// Finish は流れが終わったとき（結果を送った・受け取った後）に呼ぶ。
func (s *StreamFlow) Finish() {
	s.queue.Stop()
	s.out.Abort()
}
