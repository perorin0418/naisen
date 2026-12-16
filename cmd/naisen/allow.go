package main

import (
	"flag"
	"strings"

	"github.com/perorin0418/naisen/internal/session"
)

// 相手に許すこと（--allow・--allow-cmd）。naisen（着信を待つ電話）と naisen call（かける電話）の両方で使う。

// multiFlag は何回でも書けるフラグ（--allow-cmd）。
type multiFlag []string

func (m *multiFlag) String() string     { return strings.Join(*m, ", ") }
func (m *multiFlag) Set(v string) error { *m = append(*m, v); return nil }

// allowFlags は --allow と --allow-cmd を fs に足し、Policy を作る関数を返す。
func allowFlags(fs *flag.FlagSet) func() (*session.Policy, error) {
	allow := fs.String("allow", "", "")
	var cmds multiFlag
	fs.Var(&cmds, "allow-cmd", "")
	return func() (*session.Policy, error) { return session.ParsePolicy(*allow, cmds) }
}

const allowHelp = `
相手に許すこと（省くと、相手は何でもできます）:
  --allow LIST     相手に許す依頼を、カンマ区切りで限る: run・send・get・ls・forward（none で何も許さない）。
                   send は相手がこちらにファイルを置くこと、get は相手がこちらのファイルを受け取ること、
                   ls は相手がこちらのディレクトリの一覧を見ること（naisen ls と gui）。
                   send か get を許すと、ls を書かなくても一覧は見せます
  --allow-cmd CMD  相手が run で実行できるコマンドを限る（何回でも書ける）。CMD はコマンド名と、続けてよい語
                   （例: --allow-cmd 'git status' --allow-cmd 'git log' --allow-cmd make）。
                   頼まれたコマンドラインが CMD の語で始まるときだけ実行する（git log -1 は 'git log' で許される）。
                   限っているときは、シェルを通さずに実行する（パイプ・リダイレクト・; などは使えず、* や ~ も展開しない）
`
