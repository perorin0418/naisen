package app

import (
	"errors"
	"fmt"
	"io"
	"strings"

	filetransfer "github.com/perorin0418/naisen/internal/filetransfer/app"
	line "github.com/perorin0418/naisen/internal/line/app"
	remoteexec "github.com/perorin0418/naisen/internal/remoteexec/app"
	transport "github.com/perorin0418/naisen/internal/transport/domain"
)

const replHelp = `対話プロンプトのコマンド:
  run COMMAND                 相手側でコマンドを実行する（行の残りをそのまま相手のシェルに渡す）
  send [-f] LOCAL [REMOTE]    こちらのファイル・ディレクトリを相手側に送る
  get [-f] REMOTE [LOCAL]     相手側のファイル・ディレクトリを受け取る
  ls [REMOTE]                 相手側のディレクトリの中身を表示する
  status                      通話の状態を表示する
  gui                         ドラッグ&ドロップでやり取りするウィンドウを開く（naisen gui と同じ）
  help                        この説明を表示する
  bye                         電話を切る（exit・quit・Ctrl-D でも切れます）

  -f は、置き先にすでにあれば上書きします。相手側の相対パスは相手の作業ディレクトリが基準です。
  空白を含むパスは ' か " で囲みます。実行中の run・send・get は Ctrl-C で止めます。
  相手側のコマンドに標準入力は渡しません（渡すときは別の端末から naisen run を使います）。
`

// Call は、対話プロンプトを出している通話。
type Call interface {
	Done() <-chan struct{}
	Hangup()
	Status() string
}

// Prompt は通話中の対話プロンプト。
type Prompt struct {
	In     *line.Input
	Out    io.Writer // 相手側のコマンドの標準出力と、一覧
	Err    io.Writer // 画面（標準エラー出力）
	Error  func(format string, a ...any)
	Number int // 自分の番号

	// Request は、この通話で新しい流れを始める。使い終わったら閉じる。
	Request func() (*transport.Stream, io.Closer)
	Files   filetransfer.Client
	// List は相手側のディレクトリの一覧を表示する。
	List func(st *transport.Stream, dir string) error
	// OpenGui は、この電話の gui を別のプロセスで開く。
	OpenGui func()
}

// Run は、電話が切れるか、bye で切るまで続ける。
func (p *Prompt) Run(call Call) {
	prompt := fmt.Sprintf("naisen(%d)> ", p.Number)
	for {
		fmt.Fprint(p.Err, prompt)
		select {
		case <-call.Done():
			fmt.Fprintln(p.Err)
			return
		case <-p.In.Interrupt:
			fmt.Fprintln(p.Err, "\n（電話を切るには bye）")
		case text, ok := <-p.In.Lines:
			if !ok {
				fmt.Fprintln(p.Err)
				call.Hangup()
				return
			}
			if quit := p.do(call, text); quit {
				call.Hangup()
				return
			}
		}
	}
}

func (p *Prompt) do(call Call, text string) (quit bool) {
	name, rest, _ := strings.Cut(strings.TrimSpace(text), " ")
	rest = strings.TrimSpace(rest)
	switch name {
	case "":
	case "bye", "exit", "quit", "hangup":
		return true
	case "help", "?":
		fmt.Fprint(p.Err, replHelp)
	case "status":
		fmt.Fprintln(p.Err, call.Status())
	case "gui":
		p.OpenGui()
	case "run":
		p.run(rest)
	case "ls":
		p.list(rest)
	case "send", "get":
		p.transfer(name, rest)
	default:
		fmt.Fprintf(p.Err, "知らないコマンドです: %s（help で使い方を表示します）\n", name)
	}
	return false
}

func (p *Prompt) run(command string) {
	if command == "" {
		fmt.Fprintln(p.Err, "使い方: run COMMAND")
		return
	}
	p.request(func(st *transport.Stream, cancel <-chan struct{}) {
		r := remoteexec.Request{Command: command, Stdout: p.Out, Stderr: p.Err, Cancel: cancel}
		code, err := r.Do(st)
		if err != nil {
			p.Error("%v", err)
		} else if code != 0 {
			fmt.Fprintf(p.Err, "（終了コード %d）\n", code)
		}
	})
}

func (p *Prompt) list(rest string) {
	args, err := splitArgs(rest)
	if err != nil {
		p.Error("%v", err)
		return
	}
	if len(args) > 1 {
		fmt.Fprintln(p.Err, "使い方: ls [REMOTE]")
		return
	}
	dir := ""
	if len(args) == 1 {
		dir = args[0]
	}
	p.request(func(st *transport.Stream, cancel <-chan struct{}) {
		if err := p.List(st, dir); err != nil {
			p.Error("%v", err)
		}
	})
}

func (p *Prompt) transfer(name, rest string) {
	args, err := splitArgs(rest)
	if err != nil {
		p.Error("%v", err)
		return
	}
	force := false
	if len(args) > 0 && args[0] == "-f" {
		force, args = true, args[1:]
	}
	if len(args) < 1 || len(args) > 2 {
		if name == "send" {
			fmt.Fprintln(p.Err, "使い方: send [-f] LOCAL [REMOTE]")
		} else {
			fmt.Fprintln(p.Err, "使い方: get [-f] REMOTE [LOCAL]")
		}
		return
	}
	src, dst := args[0], ""
	if len(args) == 2 {
		dst = args[1]
	}
	p.request(func(st *transport.Stream, cancel <-chan struct{}) {
		if err := Transfer(&p.Files, st, name, src, dst, force, cancel, p.Err); err != nil {
			p.Error("%v", err)
		}
	})
}

// Transfer は name（send か get）のとおりにファイルをやり取りし、結果を w に出す。
func Transfer(c *filetransfer.Client, st *transport.Stream, name, src, dst string, force bool, cancel <-chan struct{}, w io.Writer) error {
	do, done, where := c.Get, "受け取りました", ""
	if name == "send" {
		do, done, where = c.Send, "送りました", "相手側 "
	}
	r, err := do(st, src, dst, force, cancel)
	if err != nil {
		return err
	}
	fmt.Fprintf(w, "%s → %s%s（%s）\n", done, where, r.Path, r.Stats)
	return nil
}

// request は依頼を1つ実行する。実行中の Ctrl-C は依頼の取り消しにする。
func (p *Prompt) request(fn func(st *transport.Stream, cancel <-chan struct{})) {
	st, c := p.Request()
	cancel := make(chan struct{}, 1)
	done := make(chan struct{})
	go func() {
		defer close(done)
		fn(st, cancel)
	}()
	for {
		select {
		case <-done:
			c.Close()
			return
		case <-p.In.Interrupt:
			fmt.Fprintln(p.Err, "\n（取り消しています…）")
			select {
			case cancel <- struct{}{}:
			default:
			}
		}
	}
}

// splitArgs は対話プロンプトの1行を、シェルのように空白で分ける（' と " で囲める。\ で次の1文字をそのまま）。
func splitArgs(s string) ([]string, error) {
	var args []string
	var cur strings.Builder
	inArg := false
	var quote rune
	esc := false
	for _, r := range s {
		switch {
		case esc:
			cur.WriteRune(r)
			esc = false
		case quote != 0:
			if r == quote {
				quote = 0
			} else if r == '\\' && quote == '"' {
				esc = true
			} else {
				cur.WriteRune(r)
			}
		case r == '\'' || r == '"':
			quote = r
			inArg = true
		case r == '\\':
			esc = true
			inArg = true
		case r == ' ' || r == '\t':
			if inArg {
				args = append(args, cur.String())
				cur.Reset()
				inArg = false
			}
		default:
			cur.WriteRune(r)
			inArg = true
		}
	}
	if quote != 0 {
		return nil, errors.New("引用符が閉じていません")
	}
	if inArg {
		args = append(args, cur.String())
	}
	return args, nil
}
