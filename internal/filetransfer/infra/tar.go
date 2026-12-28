package infra

import (
	"archive/tar"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/perorin0418/naisen/internal/filetransfer/domain"
)

// Pack は src（ファイルかディレクトリ）を tar 形式で w に書く。
// tar の中の名前は src の最後の要素から始まる（/a/b/dir → dir/...）。
func (Disk) Pack(w io.Writer, src string) (domain.TransferStats, error) {
	var st domain.TransferStats
	abs, err := filepath.Abs(src)
	if err != nil {
		return st, err
	}
	base, err := domain.RootName(src, abs)
	if err != nil {
		return st, err
	}
	if _, err := os.Lstat(abs); err != nil {
		return st, err
	}
	tw := tar.NewWriter(w)
	err = filepath.WalkDir(abs, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(abs, p)
		if err != nil {
			return err
		}
		name := base
		if rel != "." {
			name = base + "/" + filepath.ToSlash(rel)
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		link := ""
		if info.Mode()&fs.ModeSymlink != 0 {
			if link, err = os.Readlink(p); err != nil {
				return err
			}
		}
		if !info.Mode().IsRegular() && !info.IsDir() && info.Mode()&fs.ModeSymlink == 0 {
			return nil // デバイスやソケットなどは送らない
		}
		hdr, err := tar.FileInfoHeader(info, link)
		if err != nil {
			return err
		}
		hdr.Name = name
		if info.IsDir() {
			hdr.Name += "/"
		}
		// 所有者の情報は相手側では意味がないので入れない
		hdr.Uid, hdr.Gid, hdr.Uname, hdr.Gname = 0, 0, "", ""
		if err := tw.WriteHeader(hdr); err != nil {
			return err
		}
		if info.Mode().IsRegular() {
			f, err := os.Open(p)
			if err != nil {
				return err
			}
			n, err := io.Copy(tw, f)
			f.Close()
			if err != nil {
				return err
			}
			st.Files++
			st.Bytes += n
		}
		return nil
	})
	if err != nil {
		return st, err
	}
	return st, tw.Close()
}

// Unpack は r の tar を dest に展開し、置いた場所の絶対パスを返す。
//
//   - dest が既存のディレクトリなら、その中に元の名前で置く
//   - そうでなければ dest という名前で置く（親ディレクトリは必要）
//   - 置き先にすでにあれば、overwrite のときだけ上書きする（ディレクトリは中身を重ねる）
//
// 展開は dest の親ディレクトリの外に出ないようにする（.. やシンボリックリンクで外を指す名前は拒否）。
func (Disk) Unpack(r io.Reader, dest string, overwrite domain.Overwrite) (string, domain.TransferStats, error) {
	var st domain.TransferStats
	abs, err := filepath.Abs(dest)
	if err != nil {
		return "", st, err
	}
	fi, err := os.Stat(abs)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", st, err
	}
	d := domain.DestinationFor(abs, err == nil && fi.IsDir())
	if d.Name != "" {
		if pfi, err := os.Stat(d.Parent); err != nil || !pfi.IsDir() {
			return "", st, fmt.Errorf("置き先のディレクトリ %s がありません", d.Parent)
		}
	}
	root, err := os.OpenRoot(d.Parent)
	if err != nil {
		return "", st, err
	}
	defer root.Close()

	tr := tar.NewReader(r)
	tree := domain.NewFileTree(d)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", st, err
		}
		rel, first, err := tree.Place(hdr.Name)
		if err != nil {
			return "", st, err
		}
		if first && !bool(overwrite) {
			if _, err := root.Lstat(rootName(rel)); err == nil {
				return "", st, fmt.Errorf("%s: %w", tree.Root(), domain.ErrExists)
			}
		}
		rel = filepath.FromSlash(rel)
		mode := fs.FileMode(hdr.Mode).Perm()
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := root.MkdirAll(rel, mode|0o700); err != nil {
				return "", st, err
			}
		case tar.TypeReg:
			if err := mkParent(root, rel); err != nil {
				return "", st, err
			}
			if fi, err := root.Lstat(rel); err == nil && fi.Mode()&fs.ModeSymlink != 0 {
				// 既存のシンボリックリンクの先に書かない
				if err := root.Remove(rel); err != nil {
					return "", st, err
				}
			}
			f, err := root.OpenFile(rel, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, mode|0o600)
			if err != nil {
				return "", st, err
			}
			n, err := io.Copy(f, tr)
			if cerr := f.Close(); err == nil {
				err = cerr
			}
			if err != nil {
				return "", st, err
			}
			_ = root.Chmod(rel, mode|0o600)
			st.Files++
			st.Bytes += n
		case tar.TypeSymlink:
			if err := mkParent(root, rel); err != nil {
				return "", st, err
			}
			if _, err := root.Lstat(rel); err == nil {
				if err := root.Remove(rel); err != nil {
					return "", st, err
				}
			}
			if err := root.Symlink(hdr.Linkname, rel); err != nil {
				return "", st, err
			}
		default:
			// それ以外の種類は無視する
		}
	}
	if tree.Empty() {
		return "", st, errors.New("受け取ったデータが空です")
	}
	return tree.Root(), st, nil
}

func mkParent(root *os.Root, rel string) error {
	d := filepath.Dir(rel)
	if d == "." {
		return nil
	}
	return root.MkdirAll(d, 0o755)
}

// rootName は、/ 区切りの相対パス rel の最上位の名前。
func rootName(rel string) string {
	top, _, _ := strings.Cut(rel, "/")
	return top
}
