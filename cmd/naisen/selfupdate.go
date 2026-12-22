package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"runtime"
	"strings"

	consoleapp "github.com/perorin0418/naisen/internal/console/app"
	consoleinfra "github.com/perorin0418/naisen/internal/console/infra"
	updateapp "github.com/perorin0418/naisen/internal/selfupdate/app"
	update "github.com/perorin0418/naisen/internal/selfupdate/domain"
	updateinfra "github.com/perorin0418/naisen/internal/selfupdate/infra"
)

func cmdSelfUpdate(args []string) int {
	cur := update.ReleaseVersion(versionString())
	o := updateapp.Options{Current: cur}
	fs, ok := parseFlags("self-update", args, func(fs *flag.FlagSet) {
		fs.BoolVar(&o.Check, "check", false, "")
		fs.StringVar(&o.Version, "version", "", "")
		fs.BoolVar(&o.Force, "f", false, "")
	})
	if !ok {
		return 2
	}
	if fs.NArg() > 0 {
		errorf("余分な引数があります: %s（naisen help self-update）", strings.Join(fs.Args(), " "))
		return 2
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		<-interrupts(consoleapp.ForcedExit)
		cancel()
	}()

	u := &updateapp.SelfUpdate{
		Source: updateinfra.NewHTTP(cur), Archive: updateinfra.Archive{}, Executable: updateinfra.Executable{},
		GOOS: runtime.GOOS, GOARCH: runtime.GOARCH,
		Fetching: func(asset string) { logf("%s を取っています…", asset) },
	}
	r, err := u.Do(ctx, o)
	if err != nil {
		errorf("%v", err)
		var re *updateapp.ReplaceError
		if errors.As(err, &re) && errors.Is(err, os.ErrPermission) {
			errorf("書き込める権限で実行してください（sudo naisen self-update など）")
		}
		return 1
	}
	switch {
	case r.Latest:
		fmt.Printf("naisen %s は最新です（リリースの最新は %s）\n", cur, r.Release)
		return 0
	case r.Available:
		fmt.Printf("naisen %s → %s に更新できます（naisen self-update）\n", cur, r.Release)
		return 1
	case r.SameAsNow:
		fmt.Printf("naisen %s は最新です（同じ版で置き換えるときは -f）\n", cur)
		return 0
	case r.NewerThan:
		fmt.Printf("naisen %s はリリースの最新（%s）より新しいので、置き換えません（戻すときは --version %s）\n", cur, r.Release, r.Release)
		return 0
	}
	fmt.Printf("naisen を %s → %s に更新しました（%s）\n", cur, r.Release, r.Exe)
	if lines := (consoleinfra.Lines{}).Infos(); len(lines) > 0 {
		fmt.Printf("起動中の電話が %d つあります。古い版のまま動いているので、切ってから起動し直してください。\n", len(lines))
	}
	return 0
}
