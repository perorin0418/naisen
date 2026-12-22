package domain

import (
	"errors"
	"fmt"
	"strings"
)

// CommandWords は、コマンドラインを sh と同じ引用符の規則で分けた語の並び。
type CommandWords []string

// AllowedCommand は --allow-cmd で許すコマンド。「コマンド名 続けてよい語…」を語に分けたもの。
type AllowedCommand CommandWords

// String は表示用の形（語を空白1つでつないだもの）。
func (c AllowedCommand) String() string { return strings.Join(c, " ") }

// Matches は words が、許されたコマンド（コマンド名と続く語）で始まるかを返す。
// コマンド名はそのまま比べる（git を許しても /tmp/git は許さない）。windows なら大文字・小文字と .exe を区別しない。
func (c AllowedCommand) Matches(words CommandWords, windows bool) bool {
	if len(words) < len(c) {
		return false
	}
	if !sameName(c[0], words[0], windows) {
		return false
	}
	for i := 1; i < len(c); i++ {
		if c[i] != words[i] {
			return false
		}
	}
	return true
}

func sameName(a, b string, windows bool) bool {
	if !windows {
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

// Split はコマンドラインを、sh と同じ引用符の規則で語に分ける。シェルを通さずに実行するために使う。
// 引用符の外のシェルの記号（; & | < > ( ) $ ` と改行）は、誤って別のコマンドを動かさないよう、エラーにする。
// * や ~ は展開せずに、そのまま渡す。windows なら \ をパスの区切りとして、そのまま扱う。
func Split(s string, windows bool) (CommandWords, error) {
	escape := !windows
	var words CommandWords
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
