package main

import (
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"strconv"

	consoleapp "github.com/perorin0418/naisen/internal/console/app"
	consoleinfra "github.com/perorin0418/naisen/internal/console/infra"
	"github.com/perorin0418/naisen/internal/console/ui"
	transferapp "github.com/perorin0418/naisen/internal/filetransfer/app"
	transferinfra "github.com/perorin0418/naisen/internal/filetransfer/infra"
	execapp "github.com/perorin0418/naisen/internal/remoteexec/app"
	transportinfra "github.com/perorin0418/naisen/internal/transport/infra"
)

// 単発コマンド: 通話中のプロセスに制御ソケットでつなぎ、依頼を1つ出す。

func parseFlags(name string, args []string, def func(fs *flag.FlagSet)) (*flag.FlagSet, bool) {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	def(fs)
	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			fmt.Print(helps[name])
		} else {
			errorf("%v（naisen help %s）", err, name)
		}
		return nil, false
	}
	return fs, true
}

// interrupts は Ctrl-C を取り消しの合図に変える。2回目の Ctrl-C で強制終了する。
func interrupts() <-chan struct{} { return consoleinfra.Interrupts(os.Stderr, execapp.ForcedExit) }

// lineFlag は --line（どの電話を使うか）を fs に足す。既定は環境変数 NAISEN_LINE。
func lineFlag(fs *flag.FlagSet) *int {
	def, _ := strconv.Atoi(os.Getenv("NAISEN_LINE"))
	return fs.Int("line", def, "")
}

var lineChoice = consoleapp.LineChoice{Lines: consoleinfra.Lines{}}

func dialOrFail(want int) (net.Conn, bool) {
	n, err := lineChoice.ForCommand(want)
	if err == nil {
		var c net.Conn
		if c, err = consoleinfra.Dial(n); err == nil {
			return c, true
		}
	}
	errorf("%v", err)
	return nil, false
}

func cmdRun(args []string) int {
	r := execapp.Request{Stdout: os.Stdout, Stderr: os.Stderr}
	var noStdin bool
	var line *int
	fs, ok := parseFlags("run", args, func(fs *flag.FlagSet) {
		fs.StringVar(&r.Dir, "C", "", "")
		fs.BoolVar(&noStdin, "n", false, "")
		line = lineFlag(fs)
	})
	if !ok {
		return 2
	}
	if fs.NArg() == 0 {
		fmt.Fprint(os.Stderr, runUsage)
		return 2
	}
	c, ok := dialOrFail(*line)
	if !ok {
		return execapp.NaisenFailure
	}
	defer c.Close()
	if !noStdin && !consoleinfra.IsTerminal(os.Stdin) {
		r.Stdin = os.Stdin
	}
	r.Command, r.Cancel = execapp.JoinArgs(fs.Args()), interrupts()
	code, err := r.Do(transportinfra.NewRequest(c))
	if err != nil {
		errorf("%v", err)
		if code == 0 {
			code = execapp.NaisenFailure
		}
	}
	return code
}

func cmdSend(args []string) int { return xferCmd("send", args) }
func cmdGet(args []string) int  { return xferCmd("get", args) }

func xferCmd(name string, args []string) int {
	var force bool
	var line *int
	fs, ok := parseFlags(name, args, func(fs *flag.FlagSet) {
		fs.BoolVar(&force, "f", false, "")
		line = lineFlag(fs)
	})
	if !ok {
		return 2
	}
	if fs.NArg() < 1 || fs.NArg() > 2 {
		fmt.Fprint(os.Stderr, helps[name])
		return 2
	}
	c, ok := dialOrFail(*line)
	if !ok {
		return execapp.NaisenFailure
	}
	defer c.Close()
	client := &transferapp.Client{Files: transferinfra.Disk{}}
	err := consoleapp.Transfer(client, transportinfra.NewRequest(c), name, fs.Arg(0), fs.Arg(1), force, interrupts(), os.Stderr)
	if err != nil {
		errorf("%v", err)
		return 1
	}
	return 0
}

func cmdLs(args []string) int {
	var asJSON bool
	var line *int
	fs, ok := parseFlags("ls", args, func(fs *flag.FlagSet) {
		fs.BoolVar(&asJSON, "json", false, "")
		line = lineFlag(fs)
	})
	if !ok {
		return 2
	}
	if fs.NArg() > 1 {
		fmt.Fprint(os.Stderr, lsUsage)
		return 2
	}
	c, ok := dialOrFail(*line)
	if !ok {
		return execapp.NaisenFailure
	}
	defer c.Close()
	if err := ui.ShowRemote(transportinfra.NewRequest(c), fs.Arg(0), asJSON, os.Stdout, os.Stderr); err != nil {
		errorf("%v", err)
		return 1
	}
	return 0
}

func cmdStatus(args []string) int {
	var line *int
	if _, ok := parseFlags("status", args, func(fs *flag.FlagSet) { line = lineFlag(fs) }); !ok {
		return 2
	}
	infos := consoleinfra.Lines{}.Infos()
	if len(infos) == 0 {
		fmt.Println("このマシンで動いている naisen はありません")
		return 1
	}
	found := false
	for _, i := range infos {
		if *line != 0 && i.Number != *line {
			continue
		}
		found = true
		if i.InCall {
			fmt.Println(i.Status)
		} else {
			fmt.Println(i.Describe())
		}
	}
	if !found {
		errorf("このマシンに番号 %d の naisen はありません", *line)
		return 1
	}
	return 0
}

func cmdHangup(args []string) int {
	var line *int
	if _, ok := parseFlags("hangup", args, func(fs *flag.FlagSet) { line = lineFlag(fs) }); !ok {
		return 2
	}
	c, ok := dialOrFail(*line)
	if !ok {
		return execapp.NaisenFailure
	}
	defer c.Close()
	if err := consoleinfra.Hangup(c); err != nil {
		errorf("%v", err)
		return 1
	}
	return 0
}
