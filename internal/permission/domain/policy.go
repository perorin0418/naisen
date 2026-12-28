// Package domain は、相手にできることの限り（--allow・--allow-cmd）の決まりを定める。
//
// 限りは、依頼を受ける側（この側）で確かめる。相手の naisen が何を送ってきても、許していない依頼は断る。
// 相手には Grant で知らせる（表示のためだけ。確かめるのは受ける側）。
package domain

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

// RequestKind は依頼の種類の名前（--allow に書く名前）。相手が使うコマンドの名前にそろえる。
type RequestKind string

const (
	Run     RequestKind = "run"     // 相手が naisen run で、この側でコマンドを実行する
	Send    RequestKind = "send"    // 相手が naisen send で、この側にファイルを置く
	Get     RequestKind = "get"     // 相手が naisen get で、この側のファイルを受け取る
	Ls      RequestKind = "ls"      // 相手が naisen ls（と gui）で、この側のディレクトリの一覧を見る
	Forward RequestKind = "forward" // 相手が naisen forward で、この側から TCP でつなぐ
)

// requestKinds は --allow に書ける名前（none を除く）。表示もこの順にする。
var requestKinds = []string{string(Run), string(Send), string(Get), string(Ls), string(Forward)}

// Grant は、この側が相手に許すこと。取り交わしで相手に知らせる形。nil なら何でも許す。
type Grant struct {
	Ops  []string `json:"ops"`            // 許す依頼の種類。null なら限らない。[] なら何も許さない
	Cmds []string `json:"cmds,omitempty"` // run で許すコマンド（「git log」のようにコマンド名と続く語）。空なら限らない
}

// Describe は g（相手に許すこと）を「run（git status だけ）、get」のように表す。nil なら何でも許す。
func (g *Grant) Describe() string {
	if g == nil {
		return "何でも（" + strings.Join(requestKinds, "・") + "）"
	}
	ops := requestKinds
	if g.Ops != nil {
		ops = g.Ops
	}
	if len(ops) == 0 {
		return "なし"
	}
	var parts []string
	for _, n := range ops {
		if n == string(Run) && len(g.Cmds) > 0 {
			n += "（" + strings.Join(g.Cmds, "・") + " だけ）"
		}
		parts = append(parts, n)
	}
	return strings.Join(parts, "、")
}

// AccessPolicy は、起動のときに決まる、相手に許すこと。nil なら何でも許す。
type AccessPolicy struct {
	ops     map[RequestKind]bool // nil なら、依頼の種類は限らない
	cmds    []AllowedCommand     // nil なら、run のコマンドは限らない
	windows bool                 // コマンドの語の分け方と比べ方を Windows のものにする
}

// Declare は --allow（カンマ区切り。空なら限らない。none なら何も許さない）と
// --allow-cmd（コマンド名と、続く語の並び。空なら限らない）から AccessPolicy を作る。どちらも空なら nil を返す。
func Declare(allow string, cmds []string, windows bool) (*AccessPolicy, error) {
	allow = strings.TrimSpace(allow)
	if allow == "" && len(cmds) == 0 {
		return nil, nil
	}
	p := &AccessPolicy{windows: windows}
	if allow != "" {
		p.ops = map[RequestKind]bool{}
		names := strings.Split(allow, ",")
		for _, n := range names {
			n = strings.ToLower(strings.TrimSpace(n))
			switch {
			case n == "none":
				if len(names) > 1 {
					return nil, errors.New("--allow の none は、ほかの名前と一緒に書けません")
				}
			case slices.Contains(requestKinds, n):
				p.ops[RequestKind(n)] = true
			default:
				return nil, fmt.Errorf("--allow に書けるのは %s か none です: %q", strings.Join(requestKinds, "・"), n)
			}
		}
	}
	for _, c := range cmds {
		words, err := Split(c, windows)
		if err != nil {
			return nil, fmt.Errorf("--allow-cmd %q: %v", c, err)
		}
		if len(words) == 0 {
			return nil, errors.New("--allow-cmd が空です")
		}
		p.cmds = append(p.cmds, AllowedCommand(words))
	}
	if p.cmds != nil && p.ops != nil && !p.ops[Run] {
		return nil, errors.New("--allow-cmd を使うときは、--allow に run も入れてください")
	}
	return p, nil
}

func (p *AccessPolicy) commandNames() []string {
	var names []string
	for _, c := range p.cmds {
		names = append(names, c.String())
	}
	return names
}

// Grant は相手に知らせる形にする。nil なら限らない。
func (p *AccessPolicy) Grant() *Grant {
	if p == nil {
		return nil
	}
	g := &Grant{Cmds: p.commandNames()}
	if p.ops != nil {
		g.Ops = []string{}
		for _, n := range requestKinds {
			if p.ops[RequestKind(n)] {
				g.Ops = append(g.Ops, n)
			}
		}
	}
	return g
}

// Check は相手から来た種類 kind の依頼を許すかを確かめる。許さないときは、その理由を返す。
func (p *AccessPolicy) Check(kind RequestKind) error {
	if p == nil || p.ops == nil || p.ops[kind] {
		return nil
	}
	// 一覧は、send・get を許すときも見せる（gui は一覧を見ながらやり取りするため。get できれば中身の名前も分かる）
	if kind == Ls && (p.ops[Send] || p.ops[Get]) {
		return nil
	}
	return fmt.Errorf("相手は %s を許していません", kind)
}

// Command は run で頼まれたコマンドライン cmdline を、許されたコマンドなら語に分けて返す。
// コマンドを限っていなければ nil, nil を返す（シェルで実行する）。
func (p *AccessPolicy) Command(cmdline string) (CommandWords, error) {
	if p == nil || p.cmds == nil {
		return nil, nil
	}
	words, err := Split(cmdline, p.windows)
	if err != nil {
		return nil, err
	}
	if len(words) == 0 {
		return nil, errors.New("コマンドが空です")
	}
	for _, c := range p.cmds {
		if c.Matches(words, p.windows) {
			return words, nil
		}
	}
	return nil, fmt.Errorf("相手は、このコマンドを許していません（許しているのは %s）", strings.Join(p.commandNames(), "・"))
}
