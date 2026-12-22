// Package infra は、頼まれたコマンドを OS のプロセスとして動かす。
package infra

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"time"

	"github.com/perorin0418/naisen/internal/remoteexec/app"
	"github.com/perorin0418/naisen/internal/remoteexec/domain"
)

// Launcher はコマンドを OS のプロセスとして起動する。
type Launcher struct{}

// Home は、この側のホームディレクトリを返す。
func (Launcher) Home() (string, error) { return os.UserHomeDir() }

// Prepare は起動するプロセスを用意する。ctx を終えると、起動したプロセスを止める。
func (Launcher) Prepare(ctx context.Context, order app.Order) (app.Process, error) {
	var cmd *exec.Cmd
	if order.Words != nil {
		cmd = directCommand(ctx, order.Words) // 許したコマンドだけを動かすため、シェルを通さない
	} else {
		cmd = shellCommand(ctx, string(order.Command))
	}
	cmd.Dir = string(order.Dir)
	p := &process{cmd: cmd}
	cmd.Stdout, p.flushOut = outputWriter(order.Stdout)
	cmd.Stderr, p.flushErr = outputWriter(order.Stderr)
	// コマンドが終わったあと、子プロセスが出力を握ったままでも待ち続けない
	cmd.WaitDelay = 3 * time.Second
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	p.stdin = stdin
	return p, nil
}

type process struct {
	cmd                *exec.Cmd
	stdin              io.WriteCloser
	flushOut, flushErr func()
}

func (p *process) Start() error          { return p.cmd.Start() }
func (p *process) Stdin() io.WriteCloser { return p.stdin }

// Wait はプロセスが終わり、出力を写し終える（か、待つのをやめる）まで待つ。
func (p *process) Wait() domain.Ended {
	err := p.cmd.Wait()
	if err == nil {
		return domain.Ended{Exited: true}
	}
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		c := ee.ExitCode()
		return domain.Ended{Exited: true, Signaled: c < 0, Code: c}
	}
	return domain.Ended{}
}

// Flush は、文字の途中で持ち越した出力を書き出す。
func (p *process) Flush() {
	p.flushOut()
	p.flushErr()
}
