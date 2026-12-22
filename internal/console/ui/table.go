// Package ui は、利用者に見せる画面（gui のページと、端末の表）。
package ui

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	filetransfer "github.com/perorin0418/naisen/internal/filetransfer/app"
	filetransferdomain "github.com/perorin0418/naisen/internal/filetransfer/domain"
	transport "github.com/perorin0418/naisen/internal/transport/domain"
)

// GuiPage は naisen gui のページ。
//
//go:embed gui.html
var GuiPage []byte

// PrintTable は表を、全角文字を2文字分の幅として列をそろえて表示する。
func PrintTable(w io.Writer, rows [][]string) {
	widths := map[int]int{}
	for _, r := range rows {
		for i, c := range r {
			widths[i] = max(widths[i], dispWidth(c))
		}
	}
	for _, r := range rows {
		var b strings.Builder
		b.WriteString("  ")
		for i, c := range r {
			b.WriteString(c)
			if i < len(r)-1 {
				b.WriteString(strings.Repeat(" ", widths[i]-dispWidth(c)+2))
			}
		}
		fmt.Fprintln(w, b.String())
	}
}

// dispWidth は端末での表示幅（全角文字は2）を返す。
func dispWidth(s string) int {
	n := 0
	for _, r := range s {
		switch {
		case r >= 0x1100 && (r <= 0x115f || r == 0x2329 || r == 0x232a ||
			(r >= 0x2e80 && r <= 0xa4cf && r != 0x303f) || (r >= 0xac00 && r <= 0xd7a3) ||
			(r >= 0xf900 && r <= 0xfaff) || (r >= 0xfe30 && r <= 0xfe4f) || (r >= 0xff00 && r <= 0xff60) ||
			(r >= 0xffe0 && r <= 0xffe6) || (r >= 0x1f300 && r <= 0x1f64f) || (r >= 0x20000 && r <= 0x3fffd)):
			n += 2
		default:
			n++
		}
	}
	return n
}

// ShowRemote は相手側の dir の一覧を w に表示する。一覧したディレクトリの場所は errw に出す。
func ShowRemote(st *transport.Stream, dir string, asJSON bool, w, errw io.Writer) error {
	l, err := filetransfer.List(st, dir)
	if err != nil {
		return err
	}
	if asJSON {
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		return enc.Encode(l)
	}
	fmt.Fprintf(errw, "相手側 %s:\n", l.Path)
	printListing(w, l)
	return nil
}

func printListing(w io.Writer, l *filetransferdomain.Listing) {
	sizeW := 1
	for _, e := range l.Entries {
		if !e.Dir {
			sizeW = max(sizeW, len(strconv.FormatInt(e.Size, 10)))
		}
	}
	for _, e := range l.Entries {
		size, name := "-", e.Name
		if !e.Dir {
			size = strconv.FormatInt(e.Size, 10)
		}
		if e.Dir {
			name += "/"
		}
		if e.Link {
			name += "@"
		}
		fmt.Fprintf(w, "%s  %*s  %s\n", time.Unix(e.MTime, 0).Format("2006-01-02 15:04"), sizeW, size, name)
	}
}
