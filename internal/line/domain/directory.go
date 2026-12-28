package domain

import (
	"fmt"
	"sort"
)

// Directory は電話帳（見つけた内線の一覧）。Addr に、見つけたホストが入る。
type Directory struct{ Entries []*CallInfo }

// NewDirectory は、TCP と UDP で見つけた内線をまとめる。同じ内線（同じユーザー・ホスト・番号・作業ディレクトリ）は
// TCP で見つけたほうを残す。
func NewDirectory(tcp, udp []*CallInfo) *Directory {
	key := func(h *CallInfo) string {
		return fmt.Sprintf("%s|%s|%d|%s", h.User, h.Host, h.Number, h.Cwd)
	}
	sortPhones(tcp)
	seen := map[string]bool{}
	d := &Directory{}
	for _, h := range tcp {
		seen[key(h)] = true
		d.Entries = append(d.Entries, h)
	}
	var rest []*CallInfo
	for _, h := range udp {
		if !seen[key(h)] {
			seen[key(h)] = true
			rest = append(rest, h)
		}
	}
	sortPhones(rest)
	d.Entries = append(d.Entries, rest...)
	return d
}

func sortPhones(list []*CallInfo) {
	sort.SliceStable(list, func(i, j int) bool {
		if list[i].Addr != list[j].Addr {
			return list[i].Addr < list[j].Addr
		}
		return list[i].Number < list[j].Number
	})
}

// Target は「番号@ホスト」の形のかけ方。
func (h *CallInfo) Target() string { return fmt.Sprintf("%d@%s", h.Number, h.Addr) }

func (h *CallInfo) state() string {
	switch {
	case h.Version != Version:
		return fmt.Sprintf("版が違う（%d）", h.Version)
	case h.Busy:
		return "話し中"
	}
	return "待ち受け中"
}

// Rows は表にする行（1行目は見出し）を返す。
func (d *Directory) Rows() [][]string {
	rows := [][]string{{"かけ方", "状態", "取り方", "相手", "作業ディレクトリ"}}
	for _, h := range d.Entries {
		rows = append(rows, []string{h.Target(), h.state(), AnswerMode(h.Auto).String(), h.User + "@" + h.Host, h.Cwd})
	}
	return rows
}
