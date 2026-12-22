package main

import (
	"flag"
	"fmt"
	"io"
	"os"

	consoleapp "github.com/perorin0418/naisen/internal/console/app"
	consoleinfra "github.com/perorin0418/naisen/internal/console/infra"
	forwardapp "github.com/perorin0418/naisen/internal/portforward/app"
	forward "github.com/perorin0418/naisen/internal/portforward/domain"
	forwardinfra "github.com/perorin0418/naisen/internal/portforward/infra"
	transport "github.com/perorin0418/naisen/internal/transport/domain"
)

func cmdForward(args []string) int {
	var spec forward.ForwardSpec
	var line *int
	fs, ok := parseFlags("forward", args, func(fs *flag.FlagSet) {
		fs.StringVar(&spec.Bind, "bind", forward.DefaultBind, "")
		line = lineFlag(fs)
	})
	if !ok {
		return 2
	}
	if fs.NArg() != 2 {
		fmt.Fprint(os.Stderr, forwardUsage)
		return 2
	}
	var err error
	if spec.Port, err = forward.ParsePort(fs.Arg(0)); err != nil {
		errorf("待ち受けるポートが正しくありません: %s", fs.Arg(0))
		return 2
	}
	if spec.Target, err = forwardinfra.ParseTarget(fs.Arg(1)); err != nil {
		errorf("宛先が正しくありません: %s（PORT か HOST:PORT）", fs.Arg(1))
		return 2
	}
	n, err := lineChoice.ForCommand(*line)
	if err != nil {
		errorf("%v", err)
		return consoleapp.NoPhone
	}
	ln, err := forwardinfra.Listen(spec)
	if err != nil {
		errorf("待ち受けられません: %v", err)
		return 1
	}
	defer ln.Close()
	logf("%s → 相手側の %s を転送しています（番号 %d の電話。終わるには Ctrl-C）", ln.Addr(), spec.Target, n)
	err = forwardapp.Forward{Target: spec.Target}.Serve(ln, func() (*transport.Stream, io.Closer, error) { return consoleinfra.Open(n) }, errorf)
	errorf("%v", err)
	return 1
}
