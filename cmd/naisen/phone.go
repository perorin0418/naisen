package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"runtime"
	"strings"

	consoleapp "github.com/perorin0418/naisen/internal/console/app"
	consoleinfra "github.com/perorin0418/naisen/internal/console/infra"
	"github.com/perorin0418/naisen/internal/console/ui"
	transferapp "github.com/perorin0418/naisen/internal/filetransfer/app"
	transferinfra "github.com/perorin0418/naisen/internal/filetransfer/infra"
	lineapp "github.com/perorin0418/naisen/internal/line/app"
	lineinfra "github.com/perorin0418/naisen/internal/line/infra"
	permission "github.com/perorin0418/naisen/internal/permission/app"
	forwardapp "github.com/perorin0418/naisen/internal/portforward/app"
	forwardinfra "github.com/perorin0418/naisen/internal/portforward/infra"
	execapp "github.com/perorin0418/naisen/internal/remoteexec/app"
	execinfra "github.com/perorin0418/naisen/internal/remoteexec/infra"
	transport "github.com/perorin0418/naisen/internal/transport/domain"
	transportinfra "github.com/perorin0418/naisen/internal/transport/infra"
)

// 電話（着信を待つ naisen・かける naisen call）と電話帳。各コンテキストを組み立てて動かす。

// multiFlag は何回でも書けるフラグ（--allow-cmd）。
type multiFlag []string

func (m *multiFlag) String() string     { return strings.Join(*m, ", ") }
func (m *multiFlag) Set(v string) error { *m = append(*m, v); return nil }

// allowFlags は、相手に許すこと（--allow・--allow-cmd）を fs に足し、判断の役を作る関数を返す。
func allowFlags(fs *flag.FlagSet) func() (*permission.Judge, error) {
	allow := fs.String("allow", "", "")
	var cmds multiFlag
	fs.Var(&cmds, "allow-cmd", "")
	return func() (*permission.Judge, error) {
		return permission.NewJudge(*allow, cmds, runtime.GOOS == "windows")
	}
}

func newScreen() *lineapp.Screen {
	return &lineapp.Screen{
		Out: os.Stderr, Log: logf, Error: errorf,
		Table: func(rows [][]string) { ui.PrintTable(os.Stderr, rows) },
	}
}

// newPhone は電話を組み立てる。waiting は着信を待つ電話か。
func newPhone(judge *permission.Judge, waiting bool) *lineapp.Phone {
	ctl := &consoleinfra.Phone{Waiting: waiting}
	phone := &lineapp.Phone{
		OpenInput: func() *lineapp.Input { return consoleinfra.NewInput(consoleinfra.IsTerminal(os.Stdin)) },
		Screen:    newScreen(), Net: lineinfra.Network{}, Reservation: ctl,
		Judge: judge, Local: lineinfra.LocalInfo(), InContainer: lineinfra.InContainer(), WorkDir: lineinfra.WorkDir,
		Connect: func(conn io.ReadWriteCloser, call *lineapp.OnCall) (lineapp.Channel, func()) {
			mux := transportinfra.NewMux(conn, call.Caller, call, newHandlers(judge, call.WorkDir))
			return mux, func() { ctl.SetCall(call, mux) }
		},
		Disconnect: func() { ctl.SetCall(nil, nil) },
	}
	phone.Prompt = func(call *lineapp.OnCall) {
		p := &consoleapp.Prompt{
			In: phone.In, Out: os.Stdout, Err: os.Stderr, Error: errorf, Number: ctl.Number(),
			Request: ctl.Request, Files: transferapp.Client{Files: transferinfra.Disk{}},
			List: func(st *transport.Stream, dir string) error {
				return ui.ShowRemote(st, dir, false, os.Stdout, os.Stderr)
			},
			OpenGui: func() {
				if err := consoleinfra.StartGui(ctl.Number(), os.Stderr); err != nil {
					errorf("%v", err)
				}
			},
		}
		p.Run(call)
	}
	return phone
}

// newHandlers は、相手からの依頼の種類ごとの処理先を作る。dir は、この側の作業ディレクトリ。
func newHandlers(judge *permission.Judge, dir string) map[string]transportinfra.Handler {
	run := &execapp.Server{Judge: judge, Launcher: execinfra.Launcher{}, WorkDir: dir, Notice: noticef}
	files := &transferapp.Server{Judge: judge, Files: transferinfra.Disk{}, WorkDir: dir, Notice: noticef}
	forward := &forwardapp.Server{Judge: judge, Dial: forwardinfra.Dial, Notice: noticef}
	return map[string]transportinfra.Handler{
		execapp.Op:         run.Serve,
		transferapp.OpPut:  files.ServePut,
		transferapp.OpGet:  files.ServeGet,
		transferapp.OpList: files.ServeList,
		forwardapp.Op:      forward.Serve,
	}
}

// noticef は、相手からの依頼の知らせを電話の画面に出す。
func noticef(format string, a ...any) { fmt.Fprintf(os.Stderr, "\r"+format+"\n", a...) }

func cmdListen(args []string) int {
	fs := flag.NewFlagSet("naisen", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	var o lineapp.ListenOptions
	fs.StringVar(&o.Bind, "bind", lineinfra.BindEnv(), "")
	fs.IntVar(&o.Number, "number", 0, "")
	fs.BoolVar(&o.Once, "once", false, "")
	fs.BoolVar(&o.Auto, "auto", false, "")
	allow := allowFlags(fs)
	if err := fs.Parse(args); err != nil || fs.NArg() > 0 {
		if err == nil {
			err = fmt.Errorf("知らないコマンドです: %s", fs.Arg(0))
		}
		errorf("%v（naisen help で使い方を表示します）", err)
		return 2
	}
	judge, err := allow()
	if err == nil {
		err = o.Check(func() bool { return consoleinfra.IsTerminal(os.Stdin) })
	}
	if err != nil {
		errorf("%v", err)
		return 2
	}
	return newPhone(judge, true).Listen(o)
}

func cmdCall(args []string) int {
	var allow func() (*permission.Judge, error)
	fs, ok := parseFlags("call", args, func(fs *flag.FlagSet) { allow = allowFlags(fs) })
	if !ok {
		return 2
	}
	judge, err := allow()
	if err != nil {
		errorf("%v", err)
		return 2
	}
	if fs.NArg() > 1 {
		errorf("引数が多すぎます（naisen help call）")
		return 2
	}
	target, err := lineapp.ParseTarget(fs.Arg(0))
	if err != nil {
		errorf("%v", err)
		return 2
	}
	return newPhone(judge, false).Call(target, lineinfra.HostEnv())
}

func cmdList(args []string) int {
	var local bool
	fs, ok := parseFlags("list", args, func(fs *flag.FlagSet) { fs.BoolVar(&local, "local", false, "") })
	if !ok {
		return 2
	}
	d := lineapp.Directory{
		Net: lineinfra.Network{}, Screen: newScreen(),
		InContainer: lineinfra.InContainer(), HostEnv: lineinfra.HostEnv(),
	}
	return d.List(strings.TrimPrefix(fs.Arg(0), "@"), local)
}
