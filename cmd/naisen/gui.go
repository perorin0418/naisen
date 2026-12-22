package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"

	consoleinfra "github.com/perorin0418/naisen/internal/console/infra"
	"github.com/perorin0418/naisen/internal/console/ui"
	transferinfra "github.com/perorin0418/naisen/internal/filetransfer/infra"
	lineinfra "github.com/perorin0418/naisen/internal/line/infra"
)

func cmdGui(args []string) int {
	var dir string
	var noOpen bool
	var line *int
	_, ok := parseFlags("gui", args, func(fs *flag.FlagSet) {
		fs.StringVar(&dir, "dir", ".", "")
		fs.BoolVar(&noOpen, "no-open", false, "")
		line = lineFlag(fs)
	})
	if !ok {
		return 2
	}
	number, err := lineChoice.ForGui(*line)
	if err != nil {
		errorf("%v", err)
		return 2
	}
	localDir, err := filepath.Abs(dir)
	if err == nil {
		if fi, serr := os.Stat(localDir); serr != nil || !fi.IsDir() {
			err = fmt.Errorf("%s はディレクトリではありません", localDir)
		}
	}
	if err != nil {
		errorf("%v", err)
		return 2
	}
	g := &consoleinfra.Gui{
		Line: number, LocalDir: localDir, Self: selfName(), Page: ui.GuiPage, Disk: transferinfra.Disk{},
		NoOpen: noOpen, In: consoleinfra.NewInput(false), Screen: newScreen(),
	}
	if err := g.Run(); err != nil {
		errorf("待ち受けられません: %v", err)
		return 1
	}
	return 0
}

// selfName はこの側の user@host を返す。
func selfName() string {
	h := lineinfra.LocalInfo()
	if h.User == "" {
		return h.Host
	}
	return h.User + "@" + h.Host
}
