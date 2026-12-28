// Package infra は、操作口のための端末の入力・制御ソケット・ウィンドウ・別プロセスの起動。
package infra

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strconv"
	"syscall"

	"golang.org/x/term"

	line "github.com/perorin0418/naisen/internal/line/app"
)

// NewInput は端末からの Ctrl-C と、readLines なら入力行を受け取り始める。
func NewInput(readLines bool) *line.Input {
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	in := &line.Input{Interrupt: sig}
	if readLines {
		ch := make(chan string)
		go func() {
			sc := bufio.NewScanner(os.Stdin)
			sc.Buffer(make([]byte, 64<<10), 1<<20)
			for sc.Scan() {
				ch <- sc.Text()
			}
			close(ch)
		}()
		in.Lines = ch
	}
	return in
}

// IsTerminal は f が端末かを返す。/dev/null もデバイスファイルなので、ファイルの種類では判定できない。
func IsTerminal(f *os.File) bool { return term.IsTerminal(int(f.Fd())) }

// Interrupts は Ctrl-C を取り消しの合図に変え、w に知らせる。2回目の Ctrl-C で、終了コード code で強制終了する。
func Interrupts(w io.Writer, code int) <-chan struct{} {
	in := NewInput(false)
	cancel := make(chan struct{}, 1)
	go func() {
		n := 0
		for range in.Interrupt {
			n++
			if n >= 2 {
				os.Exit(code)
			}
			fmt.Fprintln(w, "\nnaisen: 取り消しています…（もう一度 Ctrl-C で強制終了）")
			cancel <- struct{}{}
		}
	}()
	return cancel
}

// LineEnv は、使う電話の番号の指定（環境変数 NAISEN_LINE）。無いか、数でなければ 0。
func LineEnv() int {
	n, _ := strconv.Atoi(os.Getenv("NAISEN_LINE"))
	return n
}
