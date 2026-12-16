package session

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"runtime"
	"strings"

	"github.com/perorin0418/naisen/internal/proto"
)

// 相手に許すこと（--allow・--allow-cmd）。
//
// 制限は、依頼を受ける側（この側）で確かめる。相手の naisen が何を送ってきても、許していない依頼は断る。
// 相手には Hello の Limits で知らせる（表示のためだけ。確かめるのはこの側）。

// 依頼の種類の名前（--allow に書く名前）。相手が使うコマンドの名前にそろえる。
const (
	AllowRun     = "run"     // 相手が naisen run で、この側でコマンドを実行する
	AllowSend    = "send"    // 相手が naisen send で、この側にファイルを置く
	AllowGet     = "get"     // 相手が naisen get で、この側のファイルを受け取る
	AllowLs      = "ls"      // 相手が naisen ls（と gui）で、この側のディレクトリの一覧を見る
	AllowForward = "forward" // 相手が naisen forward で、この側から TCP でつなぐ
)

// AllowNames は --allow に書ける名前（none を除く）。
var AllowNames = []string{AllowRun, AllowSend, AllowGet, AllowLs, AllowForward}

// Policy は相手に許すこと。nil なら何でも許す（これまでと同じ）。
type Policy struct {
	ops  map[string]bool // nil なら、依頼の種類は限らない
	cmds [][]string      // nil なら、run のコマンドは限らない。要素は「コマンド名 サブコマンド…」を語に分けたもの
	raw  []string        // cmds の元の書き方（表示用）
}

// ParsePolicy は --allow（カンマ区切り。空なら限らない。none なら何も許さない）と
// --allow-cmd（コマンド名と、続く語の並び。空なら限らない）から Policy を作る。どちらも空なら nil を返す。
func ParsePolicy(allow string, cmds []string) (*Policy, error) {
	allow = strings.TrimSpace(allow)
	if allow == "" && len(cmds) == 0 {
		return nil, nil
	}
	p := &Policy{}
	if allow != "" {
		p.ops = map[string]bool{}
		names := strings.Split(allow, ",")
		for _, n := range names {
			n = strings.ToLower(strings.TrimSpace(n))
			switch {
			case n == "none":
				if len(names) > 1 {
					return nil, errors.New("--allow の none は、ほかの名前と一緒に書けません")
				}
			case contains(AllowNames, n):
				p.ops[n] = true
			default:
				return nil, fmt.Errorf("--allow に書けるのは %s か none です: %q", strings.Join(AllowNames, "・"), n)
			}
		}
	}
	for _, c := range cmds {
		words, err := SplitCommand(c)
		if err != nil {
			return nil, fmt.Errorf("--allow-cmd %q: %v", c, err)
		}
		if len(words) == 0 {
			return nil, errors.New("--allow-cmd が空です")
		}
		p.cmds = append(p.cmds, words)
		p.raw = append(p.raw, strings.Join(words, " "))
	}
	if p.cmds != nil && p.ops != nil && !p.ops[AllowRun] {
		return nil, errors.New("--allow-cmd を使うときは、--allow に run も入れてください")
	}
	return p, nil
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// Limits は相手に知らせる形にする。nil なら限らない。
func (p *Policy) Limits() *proto.Limits {
	if p == nil {
		return nil
	}
	l := &proto.Limits{Cmds: p.raw}
	if p.ops != nil {
		l.Ops = []string{}
		for _, n := range AllowNames {
			if p.ops[n] {
				l.Ops = append(l.Ops, n)
			}
		}
	}
	return l
}

// DescribeLimits は l（相手に許すこと）を「run（git status だけ）、get」のように表す。nil なら何でも許す。
func DescribeLimits(l *proto.Limits) string {
	if l == nil {
		return "何でも（" + strings.Join(AllowNames, "・") + "）"
	}
	ops := AllowNames
	if l.Ops != nil {
		ops = l.Ops
	}
	if len(ops) == 0 {
		return "なし"
	}
	var parts []string
	for _, n := range ops {
		if n == AllowRun && len(l.Cmds) > 0 {
			n += "（" + strings.Join(l.Cmds, "・") + " だけ）"
		}
		parts = append(parts, n)
	}
	return strings.Join(parts, "、")
}

// check は相手から来た依頼 f を許すかを確かめる。許さないときは、その理由を返す。
func (p *Policy) check(f *proto.Frame) error {
	if p == nil || p.ops == nil {
		return nil
	}
	var name string
	switch f.Op {
	case proto.OpRun:
		name = AllowRun
	case proto.OpPut:
		name = AllowSend
	case proto.OpGet:
		name = AllowGet
	case proto.OpTCP:
		name = AllowForward
	case proto.OpList:
		// send・get を許すときも見せる（gui は一覧を見ながらやり取りするため。get できれば中身の名前も分かる）
		if p.ops[AllowLs] || p.ops[AllowSend] || p.ops[AllowGet] {
			return nil
		}
		name = AllowLs
	default:
		return nil // 知らない依頼は、あとで断る
	}
	if !p.ops[name] {
		return fmt.Errorf("相手は %s を許していません", name)
	}
	return nil
}

// command は run で頼まれたコマンドライン cmdline を、許されたコマンドなら語に分けて返す。
// コマンドを限っていなければ nil, nil を返す（シェルで実行する）。
func (p *Policy) command(cmdline string) ([]string, error) {
	if p == nil || p.cmds == nil {
		return nil, nil
	}
	words, err := SplitCommand(cmdline)
	if err != nil {
		return nil, err
	}
	if len(words) == 0 {
		return nil, errors.New("コマンドが空です")
	}
	for _, c := range p.cmds {
		if matchCommand(c, words) {
			return words, nil
		}
	}
	return nil, fmt.Errorf("相手は、このコマンドを許していません（許しているのは %s）", strings.Join(p.raw, "・"))
}

// matchCommand は words が、許されたコマンド allowed（コマンド名と続く語）で始まるかを返す。
// コマンド名はそのまま比べる（git を許しても /tmp/git は許さない）。Windows では大文字・小文字と .exe を区別しない。
func matchCommand(allowed, words []string) bool {
	if len(words) < len(allowed) {
		return false
	}
	if !sameName(allowed[0], words[0]) {
		return false
	}
	for i := 1; i < len(allowed); i++ {
		if allowed[i] != words[i] {
			return false
		}
	}
	return true
}

func sameName(a, b string) bool {
	if runtime.GOOS != "windows" {
		return a == b
	}
	trim := func(s string) string {
		s = strings.ToLower(s)
		return strings.TrimSuffix(s, ".exe")
	}
	return trim(a) == trim(b)
}

// shellMeta は、シェルを通さずに実行するときに使えない記号（引用符の外）。
const shellMeta = ";&|<>()$`\n\r"

// SplitCommand はコマンドラインを、sh と同じ引用符の規則で語に分ける。シェルを通さずに実行するために使う。
// 引用符の外のシェルの記号（; & | < > ( ) $ ` と改行）は、誤って別のコマンドを動かさないよう、エラーにする。
// * や ~ は展開せずに、そのまま渡す。Windows では \ をパスの区切りとして、そのまま扱う。
func SplitCommand(s string) ([]string, error) {
	escape := runtime.GOOS != "windows"
	var words []string
	var cur strings.Builder
	inWord := false
	rs := []rune(s)
	for i := 0; i < len(rs); i++ {
		r := rs[i]
		switch {
		case r == ' ' || r == '\t':
			if inWord {
				words = append(words, cur.String())
				cur.Reset()
				inWord = false
			}
		case r == '\'':
			inWord = true
			j := i + 1
			for j < len(rs) && rs[j] != '\'' {
				j++
			}
			if j >= len(rs) {
				return nil, errors.New("' が閉じていません")
			}
			cur.WriteString(string(rs[i+1 : j]))
			i = j
		case r == '"':
			inWord = true
			j := i + 1
			for ; j < len(rs) && rs[j] != '"'; j++ {
				c := rs[j]
				switch {
				case escape && c == '\\' && j+1 < len(rs) && strings.ContainsRune("\"\\$`", rs[j+1]):
					j++
					c = rs[j]
				case c == '$' || c == '`':
					return nil, fmt.Errorf("シェルを通さずに実行するので、%c は使えません（' で囲めば文字として渡せます）", c)
				}
				cur.WriteRune(c)
			}
			if j >= len(rs) {
				return nil, errors.New(`" が閉じていません`)
			}
			i = j
		case escape && r == '\\':
			if i+1 >= len(rs) {
				return nil, errors.New(`末尾の \ の後に文字がありません`)
			}
			i++
			inWord = true
			cur.WriteRune(rs[i])
		case strings.ContainsRune(shellMeta, r):
			return nil, fmt.Errorf("シェルを通さずに実行するので、%q は使えません（引用符で囲めば文字として渡せます）", string(r))
		default:
			inWord = true
			cur.WriteRune(r)
		}
	}
	if inWord {
		words = append(words, cur.String())
	}
	return words, nil
}

// directCommand は words をシェルを通さずに実行するコマンドを作る。
func directCommand(ctx context.Context, words []string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, words[0], words[1:]...)
	prepareCommand(cmd)
	return cmd
}
