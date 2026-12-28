package infra

import (
	"os"
	"path/filepath"
	"runtime"
)

// Executable は実行中の naisen のファイル。
type Executable struct{}

// Path は実行中の naisen のファイルの場所（シンボリックリンクはたどった先）を返す。
func (Executable) Path() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(exe)
}

// Replace は exe を bin の中身で置き換える。
// 同じディレクトリに一時ファイルを作ってから rename するので、途中で失敗しても exe は壊れない。
// Windows は実行中のファイルを上書きできないので、先に exe を exe.old に退けてから置き、
// exe.old は次に naisen を起動したときに消す（RemoveOld）。
func (Executable) Replace(exe string, bin []byte) error {
	mode := os.FileMode(0o755)
	if st, err := os.Stat(exe); err == nil {
		mode = st.Mode().Perm() | 0o111
	}
	dir := filepath.Dir(exe)
	tmp, err := os.CreateTemp(dir, ".naisen-update-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName) // rename したあとは何もしない
	if _, err := tmp.Write(bin); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmpName, mode); err != nil {
		return err
	}
	if runtime.GOOS == "windows" {
		old := exe + ".old"
		os.Remove(old)
		if err := os.Rename(exe, old); err != nil {
			return err
		}
		if err := os.Rename(tmpName, exe); err != nil {
			os.Rename(old, exe) // 元に戻す
			return err
		}
		return nil
	}
	return os.Rename(tmpName, exe)
}

// RemoveOld は Windows で self-update が退けた naisen.exe.old を消す（使用中なら何もしない）。
func (e Executable) RemoveOld() {
	if runtime.GOOS != "windows" {
		return
	}
	if exe, err := e.Path(); err == nil {
		os.Remove(exe + ".old")
	}
}
