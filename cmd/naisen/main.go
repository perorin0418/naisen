// naisen は koya の中（コンテナ）と外（ホスト）の間で、ファイルとコマンドをやり取りするためのコマンド。
//
// ホストで naisen を起動して待ち受け、koya の中から naisen call で発信する。
// ホストで受諾すると通話が始まり、どちらの側からも相手側でのコマンドの実行とファイルの送受信ができる。
package main

import (
	"fmt"
	"os"
	"runtime/debug"

	updateinfra "github.com/perorin0418/naisen/internal/selfupdate/infra"
)

// version はビルド時に -ldflags "-X main.version=..." で埋め込む。
var version = ""

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	updateinfra.Executable{}.RemoveOld()
	if len(args) > 0 {
		switch args[0] {
		case "call":
			return cmdCall(args[1:])
		case "run":
			return cmdRun(args[1:])
		case "send":
			return cmdSend(args[1:])
		case "get":
			return cmdGet(args[1:])
		case "ls":
			return cmdLs(args[1:])
		case "gui":
			return cmdGui(args[1:])
		case "forward":
			return cmdForward(args[1:])
		case "list":
			return cmdList(args[1:])
		case "status":
			return cmdStatus(args[1:])
		case "hangup":
			return cmdHangup(args[1:])
		case "self-update":
			return cmdSelfUpdate(args[1:])
		case "listen":
			return cmdListen(args[1:])
		case "version", "--version":
			fmt.Println("naisen", versionString())
			return 0
		case "help", "-h", "--help":
			if len(args) > 1 {
				if h, ok := helps[args[1]]; ok {
					fmt.Print(h)
					return 0
				}
			}
			fmt.Print(usage)
			return 0
		}
	}
	return cmdListen(args)
}

func versionString() string {
	if version != "" {
		return version
	}
	if bi, ok := debug.ReadBuildInfo(); ok && bi.Main.Version != "" {
		return bi.Main.Version
	}
	return "(devel)"
}

func errorf(format string, a ...any) {
	fmt.Fprintf(os.Stderr, "naisen: "+format+"\n", a...)
}

func logf(format string, a ...any) {
	fmt.Fprintf(os.Stderr, "\rnaisen: "+format+"\n", a...)
}
