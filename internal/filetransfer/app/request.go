package app

import (
	"encoding/json"
	"errors"
	"io"

	"github.com/perorin0418/naisen/internal/filetransfer/domain"
	transport "github.com/perorin0418/naisen/internal/transport/domain"
)

// Result は send・get の結果。
type Result struct {
	Path  string // 置いた場所（send なら相手側、get ならこの側）
	Stats string
}

// Client は、相手側とのファイルのやり取りを頼む。cancel に値が届くと、相手に取り消しを送る（Ctrl-C）。
type Client struct{ Files Files }

// Send はこの側の local を相手側の remote（空なら相手の作業ディレクトリ）に送る。
func (c *Client) Send(st *transport.Stream, local, remote string, force bool, cancel <-chan struct{}) (Result, error) {
	if err := st.Open(OpPut, "", "", remote, force); err != nil {
		return Result{}, err
	}
	cw := &cancelWriter{w: st.Writer(transport.KindTar)}
	giveUp := func() { cw.canceled.Store(true); st.StopSending() }
	stop := st.CancelOn(cancel, giveUp)
	defer stop()
	packErr := make(chan error, 1)
	go func() {
		if _, err := pack(cw, c.Files, local); err != nil {
			st.Cancel()
			packErr <- err
			return
		}
		_ = st.End(transport.KindTarEOF)
		packErr <- nil
	}()
	for {
		f, err := st.Next()
		if err != nil {
			return Result{}, err
		}
		if f.Type != transport.KindResult {
			continue
		}
		// 相手側が先に失敗したとき（すでにあるなど）は、まとめるのをやめる
		giveUp()
		perr := <-packErr
		canceled := transport.ErrCanceled
		if perr != nil && !errors.Is(perr, canceled) && (f.Err == "" || f.Err == canceled.Error()) {
			return Result{}, perr // この側で読めなかった
		}
		if f.Err != "" {
			return Result{}, errors.New(f.Err)
		}
		return Result{Path: f.Path, Stats: f.Msg}, nil
	}
}

// Get は相手側の remote を、この側の local（空ならカレントディレクトリ）に受け取る。
func (c *Client) Get(st *transport.Stream, remote, local string, force bool, cancel <-chan struct{}) (Result, error) {
	if local == "" {
		local = "."
	}
	if err := st.Open(OpGet, "", "", remote, false); err != nil {
		return Result{}, err
	}
	stop := st.CancelOn(cancel, nil)
	defer stop()
	pr, pw := io.Pipe()
	resCh := make(chan unpacked, 1)
	go func() {
		p, stats, err := c.Files.Unpack(pr, local, domain.Overwrite(force))
		if err != nil {
			pr.CloseWithError(err)
			// 受け取れないので、相手に送るのをやめてもらう
			st.Cancel()
		} else {
			pr.Close()
		}
		resCh <- unpacked{p, stats, err}
	}()
	for {
		f, err := st.Next()
		if err != nil {
			pw.CloseWithError(err)
			<-resCh
			return Result{}, err
		}
		switch f.Type {
		case transport.KindTar:
			_, _ = pw.Write(f.Data)
		case transport.KindTarEOF:
			pw.Close()
		case transport.KindResult:
			if f.Err != "" {
				pw.CloseWithError(errors.New(f.Err))
			} else {
				pw.Close()
			}
			// 失敗の理由は、この側の展開の失敗か、相手側の失敗（パイプ経由で展開に伝わる）
			r := <-resCh
			if r.err != nil {
				return Result{}, r.err
			}
			return Result{Path: r.path, Stats: r.stats.String()}, nil
		}
	}
}

// List は相手側のディレクトリ dir（空なら相手の作業ディレクトリ）の一覧を返す。
func List(st *transport.Stream, dir string) (*domain.Listing, error) {
	if err := st.Open(OpList, "", "", dir, false); err != nil {
		return nil, err
	}
	for {
		f, err := st.Next()
		if err != nil {
			return nil, err
		}
		if f.Type != transport.KindResult {
			continue
		}
		if f.Err != "" {
			return nil, errors.New(f.Err)
		}
		var l domain.Listing
		if err := json.Unmarshal([]byte(f.Msg), &l); err != nil {
			return nil, err
		}
		return &l, nil
	}
}
