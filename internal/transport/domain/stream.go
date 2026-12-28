package domain

import (
	"errors"
	"io"
)

// Stream は流れの片方の端。各仕事（実行・ファイル・転送）と操作口は、これだけを使って相手とやり取りする。
//
//   - 流れを受けた側（NewReceived）: 始まりの枠の項目を読み、届いた枠を Frames で受け取り、結果を1つ返す
//   - 流れを始めた側（NewRequester）: Open で始め、Next で結果まで読む。相手は通話中のプロセス（制御ソケットか、
//     対話プロンプトのパイプ）で、流量の空きも通話中のプロセスが返す
type Stream struct {
	open *Frame
	send func(*Frame) error
	out  *Window

	flow *StreamFlow            // 受けた側だけ
	next func() (*Frame, error) // 始めた側だけ
}

// NewReceived は、始まりの枠 open で相手が始めた流れの、受けた側の端を作る。
func NewReceived(open *Frame, flow *StreamFlow) *Stream {
	return &Stream{open: open, flow: flow, send: flow.Send, out: flow.out}
}

// NewRequester は、流れを始める側の端を作る。send・next は通話中のプロセスとの枠の読み書き。
func NewRequester(send func(*Frame) error, next func() (*Frame, error)) *Stream {
	return &Stream{send: send, next: next, out: NewWindow()}
}

// 流れを受けた側

// Command は始まりの枠の cmd。
func (s *Stream) Command() string { return s.open.Cmd }

// Dir は始まりの枠の dir。
func (s *Stream) Dir() string { return s.open.Dir }

// Path は始まりの枠の path。
func (s *Stream) Path() string { return s.open.Path }

// Force は始まりの枠の force。
func (s *Stream) Force() bool { return s.open.Force }

// Frames は、届いた枠が届いた順に出てくるチャネル。接続が終わると閉じる。
func (s *Stream) Frames() <-chan *Frame { return s.flow.Frames() }

// Ack は、届いたデータを n バイト処理したことを記録する（ある程度たまると相手に返る）。
func (s *Stream) Ack(n int) { s.flow.Ack(n) }

// Canceled は、取り消された（または流れが終わった）ときに閉じる。
func (s *Stream) Canceled() <-chan struct{} { return s.out.Done() }

// Finish は結果を返す。これで流れが終わる。
func (s *Stream) Finish(code int, path, msg, errText string) {
	_ = s.send(&Frame{Type: KindResult, Code: code, Path: path, Msg: msg, Err: errText})
}

// 流れを始めた側

func lost(err error) error {
	return errors.New("通話中のプロセスとの接続が切れました: " + err.Error())
}

// Open は依頼の種類 op で流れを始める。
func (s *Stream) Open(op, cmd, dir, path string, force bool) error {
	if err := s.send(&Frame{Type: KindOpen, Op: op, Cmd: cmd, Dir: dir, Path: path, Force: force}); err != nil {
		return lost(err)
	}
	return nil
}

// Next は届いた枠を1つ読む。流量の返事は、ここで反映して渡さない。
func (s *Stream) Next() (*Frame, error) {
	for {
		f, err := s.next()
		if err != nil {
			return nil, lost(err)
		}
		if f.Type == KindWindowAck {
			s.out.Grant(f.Win)
			continue
		}
		return f, nil
	}
}

// Cancel は取り消しを送る。
func (s *Stream) Cancel() { _ = s.send(&Frame{Type: KindCancel}) }

// CancelOn は、cancel に値が届くたびに onCancel を呼んでから取り消しを送る（Ctrl-C）。stop を呼ぶとやめる。
func (s *Stream) CancelOn(cancel <-chan struct{}, onCancel func()) (stop func()) {
	done := make(chan struct{})
	go func() {
		for {
			select {
			case <-cancel:
				if onCancel != nil {
					onCancel()
				}
				s.Cancel()
			case <-done:
				return
			}
		}
	}()
	return func() { close(done) }
}

// StopSending は、これ以上データを送らないようにし、流量の空きを待っている処理を止める。
func (s *Stream) StopSending() { s.out.Abort() }

// 両方の側

// Writer は、書かれたデータを種類 kind のデータの枠として、流量の範囲で送る io.Writer を返す。
func (s *Stream) Writer(kind string) io.Writer {
	if s.flow != nil {
		return s.flow.Writer(kind)
	}
	return &DataWriter{send: s.send, kind: kind, window: s.out}
}

// End は、データの終わりを示す種類 kind の枠を送る。
func (s *Stream) End(kind string) error { return s.send(&Frame{Type: kind}) }
