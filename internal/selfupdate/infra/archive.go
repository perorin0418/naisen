package infra

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"errors"
	"io"
	"path"

	"github.com/perorin0418/naisen/internal/selfupdate/domain"
)

// Archive は配布ファイルを開く。
type Archive struct{}

// Extract は配布ファイル（tar.gz か zip）の中身 data から naisen（naisen.exe）を取り出す。
// 配布ファイルの中身は naisen_<版>_<OS>_<CPU>/naisen と README.md。
func (Archive) Extract(asset domain.AssetName, data []byte) ([]byte, error) {
	if asset.IsZip() {
		zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			return nil, err
		}
		for _, f := range zr.File {
			if path.Base(f.Name) == asset.BinaryName() && !f.FileInfo().IsDir() {
				rc, err := f.Open()
				if err != nil {
					return nil, err
				}
				defer rc.Close()
				return io.ReadAll(rc)
			}
		}
		return nil, errors.New("naisen.exe がありません")
	}
	gz, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return nil, errors.New("naisen がありません")
		}
		if err != nil {
			return nil, err
		}
		if h.Typeflag == tar.TypeReg && path.Base(h.Name) == asset.BinaryName() {
			return io.ReadAll(tr)
		}
	}
}
