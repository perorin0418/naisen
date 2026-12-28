package app

import (
	"errors"
	"fmt"
	"io"
	"path/filepath"

	"github.com/perorin0418/naisen/internal/filetransfer/domain"
	transport "github.com/perorin0418/naisen/internal/transport/domain"
)

// GuiDisk は、gui のためのファイルの読み書きの口。
type GuiDisk interface {
	Files
	// Check は path があるかを、リンク先まで見て確かめる。
	Check(path string) (isDir bool, err error)
	// Stage は、ドロップされたファイルを置く一時ディレクトリを作る。
	Stage() (Stage, error)
	// Zip はディレクトリ dir を zip にして w に書く。
	Zip(w io.Writer, dir string)
}

// Stage は一時ディレクトリ。Close で消す。
type Stage interface {
	// Put は中身 content を、/ 区切りの相対パス rel に置く。
	Put(rel string, content io.Reader) error
	// Path は、最上位の項目 name の絶対パスを返す（空ならディレクトリそのもの）。
	Path(name string) string
	Close()
}

// Gui は、gui のウィンドウからのファイルのやり取り。
type Gui struct {
	Disk     GuiDisk
	LocalDir string // こちら側のパスの基準にするディレクトリ
	// Connect は、使う電話につないで新しい流れを始める。使い終わったら閉じる。
	Connect func() (*transport.Stream, io.Closer, error)
}

// ItemResult は、最上位の項目1つの結果。
type ItemResult struct {
	Name string `json:"name"`
	OK   bool   `json:"ok"`
	Msg  string `json:"msg"`
}

// Dropped は、ウィンドウにドロップされたファイル1つ。
type Dropped struct {
	Label   string // 誤りの文に出す名前
	Path    string // ドロップした位置からの相対パス
	Content io.ReadCloser
}

// local はこの側のパスを絶対パスにする。空なら LocalDir、~ はホームディレクトリ、相対パスは LocalDir から。
func (g *Gui) local(p string) string {
	return domain.RemotePath(p).Resolve(g.LocalDir, g.Disk.Home)
}

// LocalList はこの側（左のペーン）のディレクトリの一覧を返す。
func (g *Gui) LocalList(path string) (*domain.Listing, error) { return g.Disk.List(g.local(path)) }

// RemoteList は相手側（右のペーン）のディレクトリの一覧を返す。
func (g *Gui) RemoteList(path string) (*domain.Listing, error) {
	st, c, err := g.Connect()
	if err != nil {
		return nil, err
	}
	defer c.Close()
	return List(st, path)
}

func (g *Gui) send(src, dest string, force bool) (Result, error) {
	st, c, err := g.Connect()
	if err != nil {
		return Result{}, connectError{err}
	}
	defer c.Close()
	client := Client{Files: g.Disk}
	return client.Send(st, src, dest, force, nil)
}

// connectError は、使う電話につなげなかったことを表す。
type connectError struct{ error }

func sent(name string, r Result) ItemResult {
	return ItemResult{Name: name, OK: true, Msg: fmt.Sprintf("送りました → 相手側 %s（%s）", r.Path, r.Stats)}
}

var errNoDestination = errors.New("送り先がありません")

// Put はこの側の path を、相手側の dest に送る（左から右へのドラッグ）。
func (g *Gui) Put(path, dest string, force bool) (ItemResult, error) {
	src := g.local(path)
	if dest == "" {
		return ItemResult{}, errNoDestination
	}
	if _, err := g.Disk.Check(src); err != nil {
		return ItemResult{}, err
	}
	r, err := g.send(src, dest, force)
	if err != nil {
		return ItemResult{}, err
	}
	return sent(filepath.Base(src), r), nil
}

// Drop はドロップされたファイルを一時ディレクトリに受け、最上位の項目ごとに相手側の dest に送る。
// next は次のファイルを返す（無くなれば io.EOF）。
func (g *Gui) Drop(next func() (*Dropped, error), dest string, force bool) ([]ItemResult, error) {
	if dest == "" {
		return nil, errNoDestination
	}
	stage, err := g.Disk.Stage()
	if err != nil {
		return nil, err
	}
	defer stage.Close()
	var tops []string
	seen := map[string]bool{}
	for {
		d, err := next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		rel, top, ok := domain.DroppedName(d.Path)
		if !ok {
			return nil, fmt.Errorf("不正な名前です: %q", d.Label)
		}
		if !seen[top] {
			seen[top] = true
			tops = append(tops, top)
		}
		if err := stage.Put(rel, d.Content); err != nil {
			return nil, err
		}
		d.Content.Close()
	}
	if len(tops) == 0 {
		return nil, errors.New("送るファイルがありません（空のフォルダーは送れません）")
	}
	var res []ItemResult
	for _, top := range tops {
		r, err := g.send(stage.Path(top), dest, force)
		var ce connectError
		switch {
		case errors.As(err, &ce):
			return nil, ce.error
		case err != nil:
			res = append(res, ItemResult{Name: top, Msg: err.Error()})
		default:
			res = append(res, sent(top, r))
		}
	}
	return res, nil
}

// Get は相手側の path を、この側の dir（省略時は LocalDir）に受け取る（右から左へのドラッグ）。
func (g *Gui) Get(path, dir string, force bool) (ItemResult, error) {
	st, c, err := g.Connect()
	if err != nil {
		return ItemResult{}, err
	}
	defer c.Close()
	client := Client{Files: g.Disk}
	r, err := client.Get(st, path, g.local(dir), force, nil)
	if err != nil {
		return ItemResult{}, err
	}
	return ItemResult{Name: filepath.Base(r.Path), OK: true, Msg: fmt.Sprintf("受け取りました → %s（%s）", r.Path, r.Stats)}, nil
}

// LocalError は、相手側からは受け取れたが、この側で渡すものを用意できなかったことを表す。
type LocalError struct{ error }

// Fetched は、ウィンドウの外へ渡すために一時ディレクトリに受け取ったもの。使い終わったら Close で消す。
type Fetched struct {
	Path  string
	IsDir bool

	disk  GuiDisk
	stage Stage
}

// Close は受け取ったものを消す。
func (f *Fetched) Close() { f.stage.Close() }

// Zip はフォルダーを zip にして w に書く。
func (f *Fetched) Zip(w io.Writer) { f.disk.Zip(w, f.Path) }

// Fetch は相手側の path を、一時ディレクトリに受け取る（ウィンドウの外へのドラッグ）。
func (g *Gui) Fetch(path string) (*Fetched, error) {
	stage, err := g.Disk.Stage()
	if err != nil {
		return nil, LocalError{err}
	}
	r, err := g.fetch(path, stage)
	if err != nil {
		stage.Close()
		return nil, err
	}
	isDir, err := g.Disk.Check(r.Path)
	if err != nil {
		stage.Close()
		return nil, LocalError{err}
	}
	return &Fetched{Path: r.Path, IsDir: isDir, disk: g.Disk, stage: stage}, nil
}

func (g *Gui) fetch(path string, stage Stage) (Result, error) {
	st, c, err := g.Connect()
	if err != nil {
		return Result{}, err
	}
	defer c.Close()
	client := Client{Files: g.Disk}
	return client.Get(st, path, stage.Path(""), false, nil)
}
