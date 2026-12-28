package domain

import (
	"path/filepath"
	"sort"
	"strings"
)

// Listing はディレクトリの一覧（1階層だけ）。取り交わしと naisen ls --json でも、この形で出す。
type Listing struct {
	Path    string  `json:"path"`   // 一覧したディレクトリの絶対パス
	Parent  string  `json:"parent"` // 親ディレクトリ（最上位なら Path と同じ）
	Sep     string  `json:"sep"`    // パスの区切り文字（/ か \）
	Entries []Entry `json:"entries"`
}

// Entry は一覧の1項目。
type Entry struct {
	Name  string `json:"name"`
	Dir   bool   `json:"dir"`
	Link  bool   `json:"link,omitempty"`
	Size  int64  `json:"size"`
	MTime int64  `json:"mtime"` // UNIX 時刻（秒）
}

// DirectoryListing は、1つのディレクトリの一覧を作る。
type DirectoryListing struct {
	dir     string
	entries []Entry
}

// NewDirectoryListing は、ディレクトリ dir（絶対パス）の一覧を作り始める。
func NewDirectoryListing(dir string) *DirectoryListing {
	return &DirectoryListing{dir: dir, entries: []Entry{}}
}

// Add は項目を足す。フォルダーの大きさは 0 にする。
func (d *DirectoryListing) Add(e Entry) {
	if e.Dir {
		e.Size = 0
	}
	d.entries = append(d.entries, e)
}

// Listing は、フォルダーが先、名前（小文字にしたもの）の順に並べた一覧を返す。
func (d *DirectoryListing) Listing() *Listing {
	sort.Slice(d.entries, func(i, j int) bool {
		a, b := d.entries[i], d.entries[j]
		if a.Dir != b.Dir {
			return a.Dir
		}
		return strings.ToLower(a.Name) < strings.ToLower(b.Name)
	})
	return &Listing{Path: d.dir, Parent: filepath.Dir(d.dir), Sep: string(filepath.Separator), Entries: d.entries}
}
