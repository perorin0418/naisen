// Package app は、TCP の転送を頼む側と受ける側の手順。
package app

import (
	"errors"
	"io"

	permission "github.com/perorin0418/naisen/internal/permission/app"
	"github.com/perorin0418/naisen/internal/portforward/domain"
	transport "github.com/perorin0418/naisen/internal/transport/domain"
)

// Op は、通信路で TCP の転送を表す依頼の種類の名前。
const Op = "tcp"

// Server は、相手から頼まれた宛先に、この側から TCP でつないで中継する。
type Server struct {
	Judge  *permission.Judge
	Dial   func(target string) (io.ReadWriteCloser, error)
	Notice func(format string, a ...any) // この側の画面に知らせを出す
}

// Serve は相手から来た依頼を1つ処理し、結果を返す。
func (s *Server) Serve(st *transport.Stream) {
	var r domain.Relay
	if err := s.Judge.Forward(); err != nil {
		r.Refuse()
		s.Notice("← 相手の依頼を断りました: %v", err)
		st.Finish(126, "", "", err.Error())
		return
	}
	errText := ""
	if err := s.relay(st, &r); err != nil {
		errText = err.Error()
	}
	st.Finish(0, "", "", errText)
}

func (s *Server) relay(st *transport.Stream, r *domain.Relay) error {
	s.Notice("← 相手が TCP を転送: %s", st.Path())
	conn, err := s.Dial(st.Path())
	if err != nil {
		r.FailToConnect()
		s.Notice("← つなげませんでした: %v", err)
		return errors.New("つなげません: " + err.Error())
	}
	defer conn.Close()
	r.Connected()
	// 取り消されたら、書き込み中でもすぐに切る
	stop := make(chan struct{})
	defer close(stop)
	go func() {
		select {
		case <-st.Canceled():
			conn.Close()
		case <-stop:
		}
	}()
	err = relay(conn, st, r)
	if err != nil {
		r.Abort()
	}
	return err
}

// relay は conn と相手（流れ）の間で、両方向にデータを中継する。
// 両方向が終わる（相手から終わりが届き、conn から EOF を読む）と戻る。
func relay(conn io.ReadWriteCloser, st *transport.Stream, r *domain.Relay) error {
	readDone := make(chan error, 1)
	go func() { readDone <- copyToPeer(conn, st) }()
	frames := st.Frames()
	for r.Relaying() {
		select {
		case err := <-readDone:
			readDone = nil
			if err != nil {
				if errors.Is(err, transport.ErrCanceled) {
					return transport.ErrCanceled
				}
				return errors.New("接続が切れました: " + err.Error())
			}
			r.ReadEnded()
		case f, ok := <-frames:
			if !ok || f.Type == transport.KindCancel {
				return transport.ErrCanceled
			}
			switch f.Type {
			case transport.KindData:
				if r.Writable() {
					if _, err := conn.Write(f.Data); err != nil {
						return errors.New("送れません: " + err.Error())
					}
				}
				st.Ack(len(f.Data))
			case transport.KindDataEOF:
				closeWrite(conn)
				r.WriteEnded()
			}
		}
	}
	return nil
}

// copyToPeer は conn から読んだデータを相手に送り、EOF なら終わりを伝える。
func copyToPeer(conn io.Reader, st *transport.Stream) error {
	out := st.Writer(transport.KindData)
	buf := make([]byte, transport.ChunkSize)
	for {
		n, err := conn.Read(buf)
		if n > 0 {
			if _, werr := out.Write(buf[:n]); werr != nil {
				return werr
			}
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				return st.End(transport.KindDataEOF)
			}
			return err
		}
	}
}

// closeWrite は conn の送る向きだけを閉じる（TCP の片側の切断）。できなければ何もしない。
func closeWrite(conn io.Writer) {
	if cw, ok := conn.(interface{ CloseWrite() error }); ok {
		_ = cw.CloseWrite()
	}
}
