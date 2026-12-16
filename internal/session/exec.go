package session

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync/atomic"
	"time"

	"github.com/perorin0418/naisen/internal/proto"
	"github.com/perorin0418/naisen/internal/xfer"
)

var errCanceled = proto.ErrCanceled

// handle は相手から来た依頼を1つ処理し、結果を返す。
func (s *Session) handle(f *proto.Frame, st *stream) {
	defer s.closeStream(s.execs, f.ID, st)
	var res *proto.Frame
	if err := s.Policy.check(f); err != nil {
		s.logf("← 相手の依頼を断りました: %v", err)
		res = &proto.Frame{Err: err.Error(), Code: 126}
		res.Type, res.ID = proto.TResult, f.ID
		_ = s.peer.Write(res)
		return
	}
	switch f.Op {
	case proto.OpRun:
		res = s.execRun(f, st)
	case proto.OpPut:
		res = s.execPut(f, st)
	case proto.OpGet:
		res = s.execGet(f, st)
	case proto.OpList:
		res = s.execList(f)
	case proto.OpTCP:
		res = s.execTCP(f, st)
	default:
		res = &proto.Frame{Err: "知らない依頼です: " + f.Op}
	}
	res.Type, res.ID = proto.TResult, f.ID
	_ = s.peer.Write(res)
}

// execRun は相手から頼まれたコマンドを、この側のシェルで実行する。
func (s *Session) execRun(f *proto.Frame, st *stream) *proto.Frame {
	dir := s.resolve(f.Dir)
	words, err := s.Policy.command(f.Cmd)
	if err != nil {
		s.logf("← 相手の実行を断りました: %s（%v）", f.Cmd, err)
		return &proto.Frame{Err: err.Error(), Code: 126}
	}
	s.logf("← 相手が実行: %s", f.Cmd)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var cmd *exec.Cmd
	if words != nil {
		cmd = directCommand(ctx, words) // 許したコマンドだけを動かすため、シェルを通さない
	} else {
		cmd = shellCommand(ctx, f.Cmd)
	}
	cmd.Dir = dir
	stdout, flushOut := outputWriter(s.writer(st, proto.TStdout))
	stderr, flushErr := outputWriter(s.writer(st, proto.TStderr))
	cmd.Stdout, cmd.Stderr = stdout, stderr
	// コマンドが終わったあと、子プロセスが出力を握ったままでも待ち続けない
	cmd.WaitDelay = 3 * time.Second
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return &proto.Frame{Err: err.Error(), Code: 255}
	}
	if err := cmd.Start(); err != nil {
		return &proto.Frame{Err: "実行できません: " + err.Error(), Code: 127}
	}
	waitCh := make(chan error, 1)
	go func() { waitCh <- cmd.Wait() }()

	// 標準入力は別のゴルーチンが書く。コマンドが読まなくても、ここ（取り消し・終了を見る処理）は止まらない。
	// 書き終えた分だけ相手に返すので、読まれない分は相手側で待つ。
	stdinCh := make(chan []byte)
	go func() {
		for d := range stdinCh {
			if d == nil {
				stdin.Close()
				continue
			}
			_, _ = stdin.Write(d)
			st.in.Ack(len(d))
		}
	}()
	defer close(stdinCh)

	var pending [][]byte // 標準入力に書く順（nil は終わり）
	ch := st.ch
	canceled := false
	for {
		var in chan []byte
		var next []byte
		if len(pending) > 0 {
			in, next = stdinCh, pending[0]
		}
		select {
		case in <- next:
			pending = pending[1:]
		case err := <-waitCh:
			flushOut()
			flushErr()
			if canceled {
				return &proto.Frame{Code: 130, Msg: errCanceled.Error()}
			}
			return &proto.Frame{Code: exitCode(err)}
		case g, ok := <-ch:
			if !ok || g.Type == proto.TCancel {
				cancel()
				canceled = true
				ch = nil
				continue
			}
			switch g.Type {
			case proto.TStdin:
				if len(g.Data) > 0 {
					pending = append(pending, g.Data)
				}
			case proto.TStdinEOF:
				pending = append(pending, nil)
			}
		}
	}
}

func exitCode(err error) int {
	if err == nil {
		return 0
	}
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		if c := ee.ExitCode(); c >= 0 {
			return c
		}
		return 128 + 15 // シグナルで終わった
	}
	return 255
}

// execPut は相手から送られてきたファイルを、この側に置く。
func (s *Session) execPut(f *proto.Frame, st *stream) *proto.Frame {
	dest := s.resolve(f.Path)
	s.logf("← 相手がファイルを送ってきます → %s", dest)
	pr, pw := io.Pipe()
	type result struct {
		path string
		st   xfer.Stats
		err  error
	}
	resCh := make(chan result, 1)
	go func() {
		p, stats, err := xfer.Unpack(pr, dest, f.Force)
		if err != nil {
			pr.CloseWithError(err)
		} else {
			pr.Close()
		}
		resCh <- result{p, stats, err}
	}()
	for {
		g, ok := <-st.ch
		if !ok || g.Type == proto.TCancel {
			pw.CloseWithError(errCanceled)
			<-resCh
			s.logf("← ファイルの受け取りを取り消しました（途中まで書いたファイルが残っていることがあります）")
			return &proto.Frame{Err: errCanceled.Error()}
		}
		switch g.Type {
		case proto.TTar:
			_, _ = pw.Write(g.Data) // 展開が失敗していれば捨てる
			st.in.Ack(len(g.Data))
		case proto.TTarEOF:
			pw.Close()
			r := <-resCh
			if r.err != nil {
				s.logf("← ファイルを受け取れませんでした: %v", r.err)
				return &proto.Frame{Err: r.err.Error()}
			}
			s.logf("← 受け取りました: %s（%s）", r.path, r.st)
			return &proto.Frame{Path: r.path, Msg: r.st.String()}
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
		return 0, errCanceled
	}
	return c.w.Write(p)
}

// execGet は相手に頼まれたファイルを、tar にまとめて渡す。
func (s *Session) execGet(f *proto.Frame, st *stream) *proto.Frame {
	src := s.resolve(f.Path)
	s.logf("← 相手にファイルを渡します: %s", src)
	cw := &cancelWriter{w: s.writer(st, proto.TTar)}
	stop := make(chan struct{})
	defer close(stop)
	go func() {
		for {
			select {
			case g, ok := <-st.ch:
				if !ok || g.Type == proto.TCancel {
					cw.canceled.Store(true)
					return
				}
			case <-stop:
				return
			}
		}
	}()
	bw := bufio.NewWriterSize(cw, proto.ChunkSize)
	stats, err := xfer.Pack(bw, src)
	if err == nil {
		err = bw.Flush()
	}
	if err != nil {
		s.logf("← ファイルを渡せませんでした: %v", err)
		return &proto.Frame{Err: err.Error()}
	}
	if err := s.peer.Write(&proto.Frame{Type: proto.TTarEOF, ID: f.ID}); err != nil {
		return &proto.Frame{Err: err.Error()}
	}
	s.logf("← 渡しました: %s（%s）", src, stats)
	return &proto.Frame{Path: src, Msg: stats.String()}
}

// execTCP は相手に頼まれた宛先（f.Path の host:port）に TCP でつなぎ、相手との間でデータを中継する（forward）。
func (s *Session) execTCP(f *proto.Frame, st *stream) *proto.Frame {
	s.logf("← 相手が TCP を転送: %s", f.Path)
	conn, err := net.DialTimeout("tcp", f.Path, 10*time.Second)
	if err != nil {
		s.logf("← つなげませんでした: %v", err)
		return &proto.Frame{Err: "つなげません: " + err.Error()}
	}
	defer conn.Close()
	// 取り消されたら、書き込み中でもすぐに切る
	stop := make(chan struct{})
	defer close(stop)
	go func() {
		select {
		case <-st.out.Done():
			conn.Close()
		case <-stop:
		}
	}()
	return relayTCP(conn, st.ch, s.writer(st, proto.TData),
		func() error { return s.peer.Write(&proto.Frame{Type: proto.TDataEOF, ID: st.id}) },
		st.in.Ack)
}

// relayTCP は conn と相手（フレーム）の間で、両方向にデータを中継する。
// in は相手から届いたフレーム、out は相手にデータを送る先、eof は送る向きの終わりを相手に伝える関数、
// ack は相手から届いたデータを conn に書き終えたときに呼ぶ関数（nil なら呼ばない）。
// 両方向が終わる（相手から TDataEOF が届き、conn から EOF を読む）と戻る。結果は TResult にする内容。
func relayTCP(conn net.Conn, in <-chan *proto.Frame, out io.Writer, eof func() error, ack func(int)) *proto.Frame {
	readDone := make(chan error, 1)
	go func() {
		buf := make([]byte, proto.ChunkSize)
		for {
			n, err := conn.Read(buf)
			if n > 0 {
				if _, werr := out.Write(buf[:n]); werr != nil {
					readDone <- werr
					return
				}
			}
			if err != nil {
				if errors.Is(err, io.EOF) {
					err = eof()
				}
				readDone <- err
				return
			}
		}
	}()
	readOpen, writeOpen := true, true
	for readOpen || writeOpen {
		select {
		case err := <-readDone:
			readDone = nil
			readOpen = false
			if err != nil {
				if errors.Is(err, errCanceled) {
					return &proto.Frame{Err: errCanceled.Error()}
				}
				return &proto.Frame{Err: "接続が切れました: " + err.Error()}
			}
		case g, ok := <-in:
			if !ok || g.Type == proto.TCancel {
				return &proto.Frame{Err: errCanceled.Error()}
			}
			switch g.Type {
			case proto.TData:
				if writeOpen {
					if _, err := conn.Write(g.Data); err != nil {
						return &proto.Frame{Err: "送れません: " + err.Error()}
					}
				}
				if ack != nil {
					ack(len(g.Data))
				}
			case proto.TDataEOF:
				writeOpen = false
				closeWrite(conn)
			}
		}
	}
	return &proto.Frame{}
}

// closeWrite は conn の送る向きだけを閉じる（TCP の片側の切断）。できなければ何もしない。
func closeWrite(conn net.Conn) {
	if cw, ok := conn.(interface{ CloseWrite() error }); ok {
		_ = cw.CloseWrite()
	}
}

// execList はこの側のディレクトリの一覧を返す（相手の gui の表示用。表示が多くなるのでログは出さない）。
func (s *Session) execList(f *proto.Frame) *proto.Frame {
	dir := s.resolve(f.Path)
	l, err := ListDir(dir)
	if err != nil {
		return &proto.Frame{Err: err.Error()}
	}
	b, err := json.Marshal(l)
	if err != nil {
		return &proto.Frame{Err: err.Error()}
	}
	return &proto.Frame{Path: dir, Msg: string(b)}
}

// ListDir はこの側のディレクトリ dir（絶対パス）の一覧を作る。フォルダーが先、名前の順に並べる。
func ListDir(dir string) (*proto.Listing, error) {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	l := &proto.Listing{Path: dir, Parent: filepath.Dir(dir), Sep: string(filepath.Separator), Entries: []proto.Entry{}}
	for _, e := range ents {
		info, err := e.Info()
		if err != nil {
			continue
		}
		ent := proto.Entry{Name: e.Name(), Dir: info.IsDir(), Size: info.Size(), MTime: info.ModTime().Unix()}
		if info.Mode()&os.ModeSymlink != 0 {
			ent.Link = true
			if ti, err := os.Stat(filepath.Join(dir, e.Name())); err == nil {
				ent.Dir = ti.IsDir()
			}
		}
		if ent.Dir {
			ent.Size = 0
		}
		l.Entries = append(l.Entries, ent)
	}
	sort.Slice(l.Entries, func(i, j int) bool {
		a, b := l.Entries[i], l.Entries[j]
		if a.Dir != b.Dir {
			return a.Dir
		}
		return strings.ToLower(a.Name) < strings.ToLower(b.Name)
	})
	return l, nil
}
