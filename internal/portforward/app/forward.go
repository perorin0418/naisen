package app

import (
	"errors"
	"io"

	transport "github.com/perorin0418/naisen/internal/transport/domain"
)

// Forward は、頼む側で受けた接続1つを、相手側から宛先につないだ接続と中継する。
type Forward struct {
	Target string // 受ける側から見た宛先（ホスト:ポート）
}

// Door は、頼む側の待ち受け。
type Door interface{ Accept() (Conn, error) }

// Conn は、頼む側で受け付けた接続。
type Conn interface {
	io.ReadWriteCloser
	From() string // 接続元のアドレス
}

// Serve は、door に来た接続ごとに connect で新しい流れを始めて中継する。中継できない接続は、その接続だけを閉じて待ち受けを続ける。
// 受け付けられなくなると戻る。
func (w Forward) Serve(door Door, connect func() (*transport.Stream, io.Closer, error), report func(format string, a ...any)) error {
	for {
		conn, err := door.Accept()
		if err != nil {
			return err
		}
		go func() {
			defer conn.Close()
			st, c, err := connect()
			if err != nil {
				report("%v", err)
				return
			}
			defer c.Close()
			if err := w.Do(st, conn); err != nil {
				report("%s からの接続: %v", conn.From(), err)
			}
		}()
	}
}

// Do は conn（この側で受け付けた TCP の接続）を、流れ st で中継する。
// 両方向が終わる（または相手側でつなげない・切れる）と戻る。conn は呼び出し側が閉じる。
func (w Forward) Do(st *transport.Stream, conn io.ReadWriter) error {
	if err := st.Open(Op, "", "", w.Target, false); err != nil {
		return err
	}
	defer st.StopSending()
	done := make(chan struct{})
	defer close(done)
	// conn → 相手
	go func() {
		_, err := io.Copy(st.Writer(transport.KindData), conn)
		select {
		case <-done:
			return
		default:
		}
		if err == nil {
			_ = st.End(transport.KindDataEOF)
		} else {
			st.Cancel()
		}
	}()
	// 相手 → conn
	writeOK := true
	for {
		f, err := st.Next()
		if err != nil {
			return err
		}
		switch f.Type {
		case transport.KindData:
			if writeOK {
				if _, err := conn.Write(f.Data); err != nil {
					writeOK = false
					st.Cancel()
				}
			}
		case transport.KindDataEOF:
			closeWrite(conn)
		case transport.KindResult:
			if f.Err != "" {
				return errors.New(f.Err)
			}
			return nil
		}
	}
}
