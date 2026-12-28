// Package app は、コマンドの実行を頼む側と受ける側の手順。
package app

import (
	"context"
	"io"

	permission "github.com/perorin0418/naisen/internal/permission/app"
	permissiondomain "github.com/perorin0418/naisen/internal/permission/domain"
	"github.com/perorin0418/naisen/internal/remoteexec/domain"
	transport "github.com/perorin0418/naisen/internal/transport/domain"
)

// Op は、通信路でコマンドの実行を表す依頼の種類の名前。
const Op = "run"

// Order は、起動するコマンド。
type Order struct {
	Command        domain.ShellCommand
	Words          permissiondomain.CommandWords // nil でなければ、シェルを通さずにこの語のまま動かす
	Dir            domain.WorkDir
	Stdout, Stderr io.Writer
}

// Launcher は、コマンドをプロセスとして動かす口。
type Launcher interface {
	Home() (string, error)
	// Prepare は起動するプロセスを用意する。ctx を終えると、起動したプロセスを止める。
	Prepare(ctx context.Context, order Order) (Process, error)
}

// Process は、用意した（または動いている）プロセス。
type Process interface {
	Start() error
	Stdin() io.WriteCloser
	Wait() domain.Ended
	Flush()
}

// Server は、相手から頼まれたコマンドを、この側で実行する。
type Server struct {
	Judge    *permission.Judge
	Launcher Launcher
	WorkDir  string                        // 通話の始まりに調べた、この側の作業ディレクトリ
	Notice   func(format string, a ...any) // この側の画面に知らせを出す
}

type outcome struct {
	status   domain.ExitStatus
	msg, err string
}

// Serve は相手から来た依頼を1つ処理し、結果を返す。
func (s *Server) Serve(st *transport.Stream) {
	r := s.run(st)
	st.Finish(int(r.status), "", r.msg, r.err)
}

func (s *Server) run(st *transport.Stream) outcome {
	var ex domain.Execution
	if err := s.Judge.Run(); err != nil {
		s.Notice("← 相手の依頼を断りました: %v", err)
		return outcome{status: ex.Refuse(), err: err.Error()}
	}
	dir := domain.ResolveWorkDir(st.Dir(), s.WorkDir, s.Launcher.Home)
	words, err := s.Judge.Command(st.Command())
	if err != nil {
		s.Notice("← 相手の実行を断りました: %s（%v）", st.Command(), err)
		return outcome{status: ex.Refuse(), err: err.Error()}
	}
	s.Notice("← 相手が実行: %s", st.Command())
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	p, err := s.Launcher.Prepare(ctx, Order{
		Command: domain.ShellCommand(st.Command()), Words: words, Dir: dir,
		Stdout: st.Writer(transport.KindStdout), Stderr: st.Writer(transport.KindStderr),
	})
	if err != nil {
		return outcome{status: ex.FailToPrepare(), err: err.Error()}
	}
	if err := p.Start(); err != nil {
		return outcome{status: ex.FailToLaunch(), err: "実行できません: " + err.Error()}
	}
	ex.Launch()
	waitCh := make(chan domain.Ended, 1)
	go func() { waitCh <- p.Wait() }()

	// 標準入力は別のゴルーチンが書く。コマンドが読まなくても、ここ（取り消し・終了を見る処理）は止まらない。
	// 書き終えた分だけ相手に返すので、読まれない分は相手側で待つ。
	stdinCh := make(chan []byte)
	go func() {
		for d := range stdinCh {
			if d == nil {
				p.Stdin().Close()
				continue
			}
			_, _ = p.Stdin().Write(d)
			st.Ack(len(d))
		}
	}()
	defer close(stdinCh)

	var input domain.InputText
	frames := st.Frames()
	for {
		var in chan []byte
		next, ok := input.Next()
		if ok {
			in = stdinCh
		}
		select {
		case in <- next:
			input.Written()
		case end := <-waitCh:
			p.Flush()
			r := outcome{status: ex.Exit(end)}
			if ex.WasCanceled() {
				r.msg = transport.ErrCanceled.Error()
			}
			return r
		case f, ok := <-frames:
			if !ok || f.Type == transport.KindCancel {
				stop()
				ex.Cancel()
				frames = nil
				continue
			}
			switch f.Type {
			case transport.KindStdin:
				input.Add(f.Data)
			case transport.KindStdinEOF:
				input.End()
			}
		}
	}
}
