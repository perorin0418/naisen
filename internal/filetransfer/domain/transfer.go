// Package domain は、ファイルのやり取りの決まり（置き先・名前・一覧・件数と大きさ）を定める。
package domain

import (
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

// TransferStats は送受信した通常のファイルの数と大きさ。
type TransferStats struct {
	Files int
	Bytes int64
}

func (s TransferStats) String() string {
	return fmt.Sprintf("%d ファイル、%s", s.Files, humanSize(s.Bytes))
}

// humanSize はバイト数を読みやすい形にする。
func humanSize(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for m := n / unit; m >= unit; m /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", float64(n)/float64(div), "KMGTPE"[exp])
}

// Overwrite は、置き先にすでにあるときに上書きするか（-f）。ディレクトリは中身を重ねる。
type Overwrite bool

// ErrExists は置き先にすでにあり、上書きが許されていないときのエラー。
var ErrExists = errors.New("すでにあります（上書きするには -f を付けてください）")

// RemotePath は、頼む側が書いた、受ける側のファイル・ディレクトリの場所。
type RemotePath string

// Resolve は p を、base を基準にした絶対パスにする。
// 空なら base、~ はホームディレクトリ（home で取る。取れなければそのまま）。
func (p RemotePath) Resolve(base string, home func() (string, error)) string {
	s := string(p)
	if s == "" {
		return base
	}
	if s == "~" || strings.HasPrefix(s, "~/") || strings.HasPrefix(s, `~\`) {
		if h, err := home(); err == nil {
			s = filepath.Join(h, s[1:])
		}
	}
	if !filepath.IsAbs(s) {
		s = filepath.Join(base, s)
	}
	return filepath.Clean(s)
}

// Destination は置き先。展開は Parent の外に出ない。
type Destination struct {
	Parent string // 置く場所の親ディレクトリ（絶対パス）
	Name   string // 置く名前。空なら、送られてきた元の名前
}

// DestinationFor は置き先 abs（絶対パス）から、置く場所を決める（cp と同じ）。
// 既存のディレクトリなら、その中に元の名前で、そうでなければ abs という名前で置く。
func DestinationFor(abs string, isDir bool) Destination {
	if isDir {
		return Destination{Parent: abs}
	}
	return Destination{Parent: filepath.Dir(abs), Name: filepath.Base(abs)}
}

// RootName は、送る元 abs（絶対パス）の、まとめた中での最上位の名前を返す。最上位のディレクトリなど、送れないものは誤り。
func RootName(src, abs string) (string, error) {
	base := filepath.Base(abs)
	if base == string(filepath.Separator) || base == "." || strings.HasSuffix(base, ":") || strings.HasSuffix(base, `:\`) {
		return "", fmt.Errorf("%s は送れません（ディレクトリの中身を送るときはサブディレクトリを指定してください）", src)
	}
	return base, nil
}

// FileTree は、受け取った中身のまとまり（tar）の名前の決まり。すべての項目が、1つの最上位の名前の下にある。
type FileTree struct {
	dest Destination
	top  string // 送られてきた最上位の名前
}

// NewFileTree は dest に置く FileTree を作る。
func NewFileTree(dest Destination) *FileTree { return &FileTree{dest: dest} }

// Place は、項目の名前 name を、置く場所（Destination.Parent から見た、/ 区切りの相対パス）にする。first は最初の項目か。
func (t *FileTree) Place(name string) (rel string, first bool, err error) {
	clean, ok := insideName(strings.TrimSuffix(name, "/"))
	if !ok {
		return "", false, fmt.Errorf("不正な名前が含まれています: %q", name)
	}
	top, rest, _ := strings.Cut(clean, "/")
	if t.top == "" {
		first, t.top = true, top
		if t.dest.Name == "" {
			t.dest.Name = top
		}
	} else if top != t.top {
		return "", false, fmt.Errorf("不正な名前が含まれています: %q", name)
	}
	if rest == "" {
		return t.dest.Name, first, nil
	}
	return t.dest.Name + "/" + rest, first, nil
}

// Empty は、項目が1つも無かったかを返す。
func (t *FileTree) Empty() bool { return t.top == "" }

// Root は置いた場所の絶対パス。
func (t *FileTree) Root() string { return filepath.Join(t.dest.Parent, t.dest.Name) }

// insideName は名前（/ 区切り）を整え、外に出ない相対の名前かを返す。
func insideName(name string) (string, bool) {
	name = path.Clean(name)
	return name, name != "." && !path.IsAbs(name) && name != ".." && !strings.HasPrefix(name, "../")
}

// DroppedName は、ウィンドウにドロップされたファイルの名前を整える。外に出るものと、コロンを含むものは使えない。
func DroppedName(name string) (rel, top string, ok bool) {
	rel, ok = insideName(strings.ReplaceAll(name, `\`, "/"))
	if !ok || strings.Contains(rel, ":") {
		return "", "", false
	}
	top, _, _ = strings.Cut(rel, "/")
	return rel, top, true
}

// Transfer は、受ける側の1回の send・get。
type Transfer struct{ state transferState }

type transferState int

const (
	requested transferState = iota
	transferring
	completed
	refused
	failed
	cancelled
)

// move は、今の状態が from のどれかのときだけ to に進める。
func (t *Transfer) move(to transferState, from ...transferState) {
	if slices.Contains(from, t.state) {
		t.state = to
	}
}

// Refuse は、permission が断ったことを記録する。
func (t *Transfer) Refuse() { t.move(refused, requested) }

// Accept は、やり取りを始めたことを記録する。
func (t *Transfer) Accept() { t.move(transferring, requested) }

// Complete は、置き終えた（get なら渡し終えた）ことを記録する。
func (t *Transfer) Complete() { t.move(completed, transferring) }

// Fail は、失敗したことを記録する。
func (t *Transfer) Fail() { t.move(failed, requested, transferring) }

// Cancel は、取り消されたことを記録する。途中まで書いたファイルは残る。
func (t *Transfer) Cancel() { t.move(cancelled, requested, transferring) }
