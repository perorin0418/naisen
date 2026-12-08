package main

import (
	"flag"
	"fmt"
	"net"
	"os"
	"strconv"

	"github.com/perorin0418/naisen/internal/session"
)

const forwardUsage = `使い方: naisen forward [--line N] [--bind ADDR] LPORT [HOST:]PORT

TCP を転送します（ssh -L と同じ向き）。こちら側の LPORT で待ち受け、つながってきた接続ごとに、
相手側から HOST:PORT につないで、その間でデータを中継します。HOST を省くと相手側の localhost です。
Ctrl-C で終わります（中継中の接続も切れます）。

例:
  naisen forward 15432 5432           # こちらの 127.0.0.1:15432 → 相手側の localhost:5432
  naisen forward 8080 db.internal:80  # 宛先は相手側で解決する

オプション:
  --bind ADDR  待ち受けるアドレス（既定 127.0.0.1。0.0.0.0 にすると、ほかのマシンからも相手側につなげます）

通話が続く間だけ使えます。電話が切れると、新しい接続はつながらずに閉じます（また通話が始まれば使えます）。
` + lineHelp

func cmdForward(args []string) int {
	var bind string
	var line *int
	fs, ok := parseFlags("forward", args, func(fs *flag.FlagSet) {
		fs.StringVar(&bind, "bind", "127.0.0.1", "")
		line = lineFlag(fs)
	})
	if !ok {
		return 2
	}
	if fs.NArg() != 2 {
		fmt.Fprint(os.Stderr, forwardUsage)
		return 2
	}
	lport, err := parsePort(fs.Arg(0))
	if err != nil {
		errorf("待ち受けるポートが正しくありません: %s", fs.Arg(0))
		return 2
	}
	target, err := forwardTarget(fs.Arg(1))
	if err != nil {
		errorf("宛先が正しくありません: %s（PORT か HOST:PORT）", fs.Arg(1))
		return 2
	}
	n, err := pickLine(*line)
	if err != nil {
		errorf("%v", err)
		return 255
	}
	ln, err := net.Listen("tcp", net.JoinHostPort(bind, strconv.Itoa(lport)))
	if err != nil {
		errorf("待ち受けられません: %v", err)
		return 1
	}
	defer ln.Close()
	logf("%s → 相手側の %s を転送しています（番号 %d の電話。終わるには Ctrl-C）", ln.Addr(), target, n)
	for {
		conn, err := ln.Accept()
		if err != nil {
			errorf("%v", err)
			return 1
		}
		go func() {
			defer conn.Close()
			c, err := session.DialLine(n)
			if err != nil {
				errorf("%v", err)
				return
			}
			defer c.Close()
			if err := session.Forward(c, conn, target); err != nil {
				errorf("%s からの接続: %v", conn.RemoteAddr(), err)
			}
		}()
	}
}

func parsePort(s string) (int, error) {
	p, err := strconv.Atoi(s)
	if err != nil || p < 0 || p > 65535 {
		return 0, fmt.Errorf("ポートが正しくありません: %s", s)
	}
	return p, nil
}

// forwardTarget は PORT か HOST:PORT を host:port にする（HOST を省くと localhost）。
func forwardTarget(s string) (string, error) {
	if _, err := strconv.Atoi(s); err == nil {
		s = "localhost:" + s
	}
	host, port, err := net.SplitHostPort(s)
	if err != nil {
		return "", err
	}
	if p, err := parsePort(port); err != nil || p == 0 {
		return "", fmt.Errorf("ポートが正しくありません: %s", port)
	}
	if host == "" {
		host = "localhost"
	}
	return net.JoinHostPort(host, port), nil
}
