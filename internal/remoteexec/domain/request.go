package domain

import (
	"path/filepath"
	"strings"
)

// ShellCommand は、相手側のシェルに渡す1行のコマンドライン。
type ShellCommand string

// JoinArgs は単発コマンドの引数を空白1つでつなぐ（ssh と同じ。引用符は付け直さない）。
func JoinArgs(args []string) ShellCommand { return ShellCommand(strings.Join(args, " ")) }

// WorkDir は、頼まれたコマンドを実行するディレクトリ（絶対パス）。
type WorkDir string

// ResolveWorkDir は、相手が頼んだ作業ディレクトリ dir を、通話の始まりに調べた作業ディレクトリ base を基準にした絶対パスにする。
// 空なら base、~ はホームディレクトリ（home で取る。取れなければそのまま）。
func ResolveWorkDir(dir, base string, home func() (string, error)) WorkDir {
	if dir == "" {
		return WorkDir(base)
	}
	if dir == "~" || strings.HasPrefix(dir, "~/") || strings.HasPrefix(dir, `~\`) {
		if h, err := home(); err == nil {
			dir = filepath.Join(h, dir[1:])
		}
	}
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(base, dir)
	}
	return WorkDir(filepath.Clean(dir))
}

// InputText は、コマンドの標準入力に書く順に並べたデータ。中身は変えない。
type InputText struct{ pending [][]byte }

// Add は届いたデータを足す。空のデータは無視する。
func (in *InputText) Add(p []byte) {
	if len(p) > 0 {
		in.pending = append(in.pending, p)
	}
}

// End は、入力の終わりを足す。
func (in *InputText) End() { in.pending = append(in.pending, nil) }

// Next は次に書くデータ（nil は終わり）を返す。無ければ ok が false。
func (in *InputText) Next() (p []byte, ok bool) {
	if len(in.pending) == 0 {
		return nil, false
	}
	return in.pending[0], true
}

// Written は、Next のデータを渡し終えたことを記録する。
func (in *InputText) Written() { in.pending = in.pending[1:] }
