package main

import (
	"flag"
	"fmt"
	"os"

	consoleinfra "github.com/perorin0418/naisen/internal/console/infra"
	forwardapp "github.com/perorin0418/naisen/internal/portforward/app"
	forward "github.com/perorin0418/naisen/internal/portforward/domain"
	forwardinfra "github.com/perorin0418/naisen/internal/portforward/infra"
	transportinfra "github.com/perorin0418/naisen/internal/transport/infra"
)

func cmdForward(args []string) int {
	var spec forward.ForwardSpec
	var line *int
	fs, ok := parseFlags("forward", args, func(fs *flag.FlagSet) {
		fs.StringVar(&spec.Bind, "bind", "127.0.0.1", "")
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
		return 255
	}
	ln, err := forwardinfra.Listen(spec)
	if err != nil {
		errorf("待ち受けられません: %v", err)
		return 1
	}
	defer ln.Close()
	logf("%s → 相手側の %s を転送しています（番号 %d の電話。終わるには Ctrl-C）", ln.Addr(), spec.Target, n)
	for {
		conn, err := ln.Accept()
		if err != nil {
			errorf("%v", err)
			return 1
		}
		go func() {
			defer conn.Close()
			c, err := consoleinfra.Dial(n)
			if err != nil {
				errorf("%v", err)
				return
			}
			defer c.Close()
			if err := (forwardapp.Forward{Target: spec.Target}).Do(transportinfra.NewRequest(c), conn); err != nil {
				errorf("%s からの接続: %v", conn.RemoteAddr(), err)
			}
		}()
	}
}
