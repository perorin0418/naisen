// Package app は、ファイルのやり取りを頼む側と受ける側の手順。
package app

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"sync/atomic"

	"github.com/perorin0418/naisen/internal/filetransfer/domain"
	permission "github.com/perorin0418/naisen/internal/permission/app"
	transport "github.com/perorin0418/naisen/internal/transport/domain"
)

// 通信路で依頼の種類を表す名前。
const (
	OpPut  = "put" // 相手側にファイルを置く（send）
	OpGet  = "get" // 相手側のファイルを受け取る
	OpList = "ls"  // 相手側のディレクトリの一覧（結果は msg に JSON）
)

// Files は、この側のファイルを読み書きする口。
type Files interface {
	Home() (string, error)
	// Pack は src（ファイルかディレクトリ）を tar 形式で w に書く。
	Pack(w io.Writer, src string) (domain.TransferStats, error)
	// Unpack は r の tar を dest に展開し、置いた場所の絶対パスを返す。
	Unpack(r io.Reader, dest string, overwrite domain.Overwrite) (string, domain.TransferStats, error)
	// List はディレクトリ dir（絶対パス）の一覧を作る。
	List(dir string) (*domain.Listing, error)
}

// Server は、相手から頼まれたファイルのやり取りを、この側で行う。
type Server struct {
	Judge   *permission.Judge
	Files   Files
	WorkDir string                        // 通話の始まりに調べた、この側の作業ディレクトリ
	Notice  func(format string, a ...any) // この側の画面に知らせを出す
}

type outcome struct {
	code           int
	path, msg, err string
}

func (r outcome) finish(st *transport.Stream) { st.Finish(r.code, r.path, r.msg, r.err) }

func failure(err error) outcome { return outcome{err: err.Error()} }

func (s *Server) resolve(p string) string {
	return domain.RemotePath(p).Resolve(s.WorkDir, s.Files.Home)
}

// refuse は、許していない依頼を断る。
func (s *Server) refuse(st *transport.Stream, err error) {
	s.Notice("← 相手の依頼を断りました: %v", err)
	outcome{code: 126, err: err.Error()}.finish(st)
}

// ServePut は相手から送られてきたファイルを、この側に置く。
func (s *Server) ServePut(st *transport.Stream) {
	var t domain.Transfer
	if err := s.Judge.Send(); err != nil {
		t.Refuse()
		s.refuse(st, err)
		return
	}
	s.put(st, &t).finish(st)
}

// unpacked は展開の結果。
type unpacked struct {
	path  string
	stats domain.TransferStats
	err   error
}

func (s *Server) put(st *transport.Stream, t *domain.Transfer) outcome {
	dest := s.resolve(st.Path())
	s.Notice("← 相手がファイルを送ってきます → %s", dest)
	t.Accept()
	pr, pw := io.Pipe()
	resCh := make(chan unpacked, 1)
	go func() {
		p, stats, err := s.Files.Unpack(pr, dest, domain.Overwrite(st.Force()))
		if err != nil {
			pr.CloseWithError(err)
		} else {
			pr.Close()
		}
		resCh <- unpacked{p, stats, err}
	}()
	for {
		f, ok := <-st.Frames()
		if !ok || f.Type == transport.KindCancel {
			pw.CloseWithError(transport.ErrCanceled)
			<-resCh
			t.Cancel()
			s.Notice("← ファイルの受け取りを取り消しました（途中まで書いたファイルが残っていることがあります）")
			return failure(transport.ErrCanceled)
		}
		switch f.Type {
		case transport.KindTar:
			_, _ = pw.Write(f.Data) // 展開が失敗していれば捨てる
			st.Ack(len(f.Data))
		case transport.KindTarEOF:
			pw.Close()
			r := <-resCh
			if r.err != nil {
				t.Fail()
				s.Notice("← ファイルを受け取れませんでした: %v", r.err)
				return failure(r.err)
			}
			t.Complete()
			s.Notice("← 受け取りました: %s（%s）", r.path, r.stats)
			return outcome{path: r.path, msg: r.stats.String()}
		}
	}
}

// cancelWriter は取り消されたら書き込みを失敗させる。
type cancelWriter struct {
	w        io.Writer
	canceled atomic.Bool
}

func (c *cancelWriter) Write(p []byte) (int, error) {
	if c.canceled.Load() {
		return 0, transport.ErrCanceled
	}
	return c.w.Write(p)
}

// ServeGet は相手に頼まれたファイルを、tar にまとめて渡す。
func (s *Server) ServeGet(st *transport.Stream) {
	var t domain.Transfer
	if err := s.Judge.Get(); err != nil {
		t.Refuse()
		s.refuse(st, err)
		return
	}
	s.get(st, &t).finish(st)
}

func (s *Server) get(st *transport.Stream, t *domain.Transfer) outcome {
	src := s.resolve(st.Path())
	s.Notice("← 相手にファイルを渡します: %s", src)
	t.Accept()
	cw := &cancelWriter{w: st.Writer(transport.KindTar)}
	stop := make(chan struct{})
	defer close(stop)
	go func() {
		for {
			select {
			case f, ok := <-st.Frames():
				if !ok || f.Type == transport.KindCancel {
					cw.canceled.Store(true)
					return
				}
			case <-stop:
				return
			}
		}
	}()
	stats, err := pack(cw, s.Files, src)
	if err != nil {
		if errors.Is(err, transport.ErrCanceled) {
			t.Cancel()
		} else {
			t.Fail()
		}
		s.Notice("← ファイルを渡せませんでした: %v", err)
		return failure(err)
	}
	if err := st.End(transport.KindTarEOF); err != nil {
		t.Fail()
		return failure(err)
	}
	t.Complete()
	s.Notice("← 渡しました: %s（%s）", src, stats)
	return outcome{path: src, msg: stats.String()}
}

func pack(w io.Writer, files Files, src string) (domain.TransferStats, error) {
	bw := bufio.NewWriterSize(w, transport.ChunkSize)
	stats, err := files.Pack(bw, src)
	if err == nil {
		err = bw.Flush()
	}
	return stats, err
}

// ServeList はこの側のディレクトリの一覧を返す（相手の gui の表示用。表示が多くなるので、許した一覧の知らせは出さない）。
func (s *Server) ServeList(st *transport.Stream) {
	if err := s.Judge.List(); err != nil {
		s.refuse(st, err)
		return
	}
	s.list(st).finish(st)
}

func (s *Server) list(st *transport.Stream) outcome {
	dir := s.resolve(st.Path())
	l, err := s.Files.List(dir)
	if err != nil {
		return failure(err)
	}
	b, err := json.Marshal(l)
	if err != nil {
		return failure(err)
	}
	return outcome{path: dir, msg: string(b)}
}
