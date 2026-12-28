// Package infra は、この側のファイルシステムを読み書きする。
package infra

import (
	"archive/zip"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/perorin0418/naisen/internal/filetransfer/app"
	"github.com/perorin0418/naisen/internal/filetransfer/domain"
)

// Disk は、この側のファイルシステム。
type Disk struct{}

// Home は、この側のホームディレクトリを返す。
func (Disk) Home() (string, error) { return os.UserHomeDir() }

// Check は path があるかを、リンク先まで見て確かめる。
func (Disk) Check(path string) (isDir bool, err error) {
	fi, err := os.Stat(path)
	if err != nil {
		return false, err
	}
	return fi.IsDir(), nil
}

// List はディレクトリ dir（絶対パス）の一覧を作る。読めない項目は除く。
func (Disk) List(dir string) (*domain.Listing, error) {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	l := domain.NewDirectoryListing(dir)
	for _, e := range ents {
		info, err := e.Info()
		if err != nil {
			continue
		}
		ent := domain.Entry{Name: e.Name(), Dir: info.IsDir(), Size: info.Size(), MTime: info.ModTime().Unix()}
		if info.Mode()&os.ModeSymlink != 0 {
			ent.Link = true
			if ti, err := os.Stat(filepath.Join(dir, e.Name())); err == nil {
				ent.Dir = ti.IsDir()
			}
		}
		l.Add(ent)
	}
	return l.Listing(), nil
}

// Stage は、gui のための一時ディレクトリを作る。
func (Disk) Stage() (app.Stage, error) {
	dir, err := os.MkdirTemp("", "naisen-gui-")
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		os.RemoveAll(dir)
		return nil, err
	}
	return &stage{dir: dir, root: root}, nil
}

type stage struct {
	dir  string
	root *os.Root
}

func (s *stage) Path(name string) string { return filepath.Join(s.dir, name) }

func (s *stage) Close() {
	s.root.Close()
	os.RemoveAll(s.dir)
}

func (s *stage) Put(rel string, content io.Reader) error {
	local := filepath.FromSlash(rel)
	if d := filepath.Dir(local); d != "." {
		if err := s.root.MkdirAll(d, 0o755); err != nil {
			return err
		}
	}
	f, err := s.root.OpenFile(local, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	_, err = io.Copy(f, content)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

// Zip はディレクトリ dir を zip にして w に書く。通常のファイルとディレクトリだけを入れる。
// 途中で失敗したら、そこまでで終える（答えを書き始めているので、誤りは返せない）。
func (Disk) Zip(w io.Writer, dir string) {
	zw := zip.NewWriter(w)
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() && !d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(filepath.Dir(dir), p)
		rel = filepath.ToSlash(rel)
		info, err := d.Info()
		if err != nil {
			return err
		}
		h, err := zip.FileInfoHeader(info)
		if err != nil {
			return err
		}
		h.Name = rel
		if d.IsDir() {
			h.Name += "/"
			_, err = zw.CreateHeader(h)
			return err
		}
		h.Method = zip.Deflate
		zf, err := zw.CreateHeader(h)
		if err != nil {
			return err
		}
		f, err := os.Open(p)
		if err != nil {
			return err
		}
		defer f.Close()
		_, err = io.Copy(zf, f)
		return err
	})
	_ = zw.Close()
}
