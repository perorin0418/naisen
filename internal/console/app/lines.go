// Package app は、利用者の操作口の手順（使う電話の選び方と、対話プロンプト）。
package app

import (
	"errors"
	"fmt"
	"strings"
)

// ErrNoCall は通話中でないときのエラー。
var ErrNoCall = errors.New("通話中ではありません（先に、ホストでは naisen、koya の中では naisen call で通話を始めてください）")

// LineInfo はこのマシンの1つの電話の状態（制御ソケットの status の結果）。
type LineInfo struct {
	Number  int    `json:"number"`
	Waiting bool   `json:"waiting"`          // 着信を待つ電話（naisen）か。false なら発信した電話（naisen call）
	InCall  bool   `json:"inCall"`           // 通話中か
	Peer    string `json:"peer,omitempty"`   // 通話の相手（user@host）
	Status  string `json:"status,omitempty"` // 通話の状態の説明
}

// Describe は電話の状態を1行で表す。
func (i LineInfo) Describe() string {
	kind := "待ち受け"
	if !i.Waiting {
		kind = "発信"
	}
	if i.InCall {
		return fmt.Sprintf("番号 %d（%s、%s と通話中）", i.Number, kind, i.Peer)
	}
	return fmt.Sprintf("番号 %d（%s、通話していない）", i.Number, kind)
}

func describeAll(infos []LineInfo) string {
	var names []string
	for _, i := range infos {
		names = append(names, "  "+i.Describe())
	}
	return strings.Join(names, "\n")
}

// Lines は、このマシンの電話を調べる口。
type Lines interface {
	Infos() []LineInfo
	// Exists は番号 n の電話があるかを確かめる。
	Exists(n int) error
}

// LineChoice は使う電話を選ぶ。want は --line か NAISEN_LINE の番号（0 なら自動で選ぶ）。
type LineChoice struct{ Lines Lines }

// ForCommand は単発コマンドで使う電話の番号を決める。want が 0 なら、通話中の電話が1つだけのときにそれを選ぶ。
func (c LineChoice) ForCommand(want int) (int, error) {
	if want != 0 {
		return want, nil
	}
	infos := c.Lines.Infos()
	var talking []LineInfo
	for _, i := range infos {
		if i.InCall {
			talking = append(talking, i)
		}
	}
	switch {
	case len(talking) == 1:
		return talking[0].Number, nil
	case len(talking) > 1:
		return 0, fmt.Errorf("通話中の電話が複数あります。--line 番号 で選んでください:\n%s", describeAll(talking))
	case len(infos) > 0:
		return 0, fmt.Errorf("%v\n  このマシンの電話: %s", ErrNoCall, infos[0].Describe())
	}
	return 0, ErrNoCall
}

// ForGui は gui で使う電話の番号を決める。want が 0 なら、このマシンの電話が1つだけか、
// 通話中の電話が1つだけのときにそれを選ぶ（gui は通話の前から開いておけるため）。
func (c LineChoice) ForGui(want int) (int, error) {
	if want != 0 {
		if err := c.Lines.Exists(want); err != nil {
			return 0, err
		}
		return want, nil
	}
	infos := c.Lines.Infos()
	if len(infos) == 1 {
		return infos[0].Number, nil
	}
	if len(infos) == 0 {
		return 0, errors.New("このマシンで動いている naisen がありません（先に naisen か naisen call を起動してください）")
	}
	if n, err := c.ForCommand(0); err == nil {
		return n, nil
	}
	return 0, fmt.Errorf("このマシンの電話が複数あります。--line 番号 で選んでください:\n%s", describeAll(infos))
}
