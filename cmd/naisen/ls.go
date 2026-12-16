package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"strconv"
	"time"

	"github.com/perorin0418/naisen/internal/proto"
	"github.com/perorin0418/naisen/internal/session"
)

const lsUsage = `使い方: naisen ls [--line N] [--json] [REMOTE]

相手側のディレクトリの中身を表示します（1階層だけ。フォルダーが先、名前の順）。
REMOTE を省略すると相手の作業ディレクトリです。相対パスは相手の作業ディレクトリが基準です。
シェルやコマンドを使わずに naisen が一覧を作るので、相手の OS によらず同じ形で出ます。
相手が --allow-cmd でコマンドを限っていても使えます（--allow で ls・send・get のどれも許していなければ断られます）。

表示: 更新日時（こちらの時刻）・大きさ（バイト。フォルダーは -）・名前（フォルダーは末尾に /、シンボリックリンクは @）。
一覧したディレクトリの絶対パスは、標準エラー出力に出します。

オプション:
  --json  一覧を JSON で出す（path・parent・sep・entries。entries は name・dir・link・size・mtime（UNIX 時刻））
` + lineHelp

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
		return 255
	}
	defer c.Close()
	if err := listRemote(c, fs.Arg(0), asJSON, os.Stdout); err != nil {
		errorf("%v", err)
		return 1
	}
	return 0
}

// listRemote は相手側の dir の一覧を w に表示する。
func listRemote(c net.Conn, dir string, asJSON bool, w io.Writer) error {
	l, err := session.List(c, dir)
	if err != nil {
		return err
	}
	if asJSON {
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		return enc.Encode(l)
	}
	fmt.Fprintf(os.Stderr, "相手側 %s:\n", l.Path)
	printListing(w, l)
	return nil
}

func printListing(w io.Writer, l *proto.Listing) {
	sizeW := 1
	for _, e := range l.Entries {
		if !e.Dir {
			sizeW = max(sizeW, len(strconv.FormatInt(e.Size, 10)))
		}
	}
	for _, e := range l.Entries {
		size, name := "-", e.Name
		if !e.Dir {
			size = strconv.FormatInt(e.Size, 10)
		}
		if e.Dir {
			name += "/"
		}
		if e.Link {
			name += "@"
		}
		fmt.Fprintf(w, "%s  %*s  %s\n", time.Unix(e.MTime, 0).Format("2006-01-02 15:04"), sizeW, size, name)
	}
}
