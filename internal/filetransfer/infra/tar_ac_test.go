package infra

import (
	"archive/tar"
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/perorin0418/naisen/internal/filetransfer/domain"
)

// 受入基準 AC-0005-12・18〜21（FEAT-0005-FILES の tar の展開）のテスト。

func dirEntry(name string) *tar.Header {
	return &tar.Header{Name: name, Typeflag: tar.TypeDir, Mode: 0o755}
}

// fileEntry は、中身が 1 バイトのファイルの項目。
func fileEntry(name string) *tar.Header {
	return &tar.Header{Name: name, Typeflag: tar.TypeReg, Mode: 0o644, Size: 1}
}

func hardLink(name, to string) *tar.Header {
	return &tar.Header{Name: name, Linkname: to, Typeflag: tar.TypeLink, Mode: 0o644}
}

func makeTar(t *testing.T, hdrs ...*tar.Header) *bytes.Buffer {
	t.Helper()
	var b bytes.Buffer
	w := tar.NewWriter(&b)
	for _, h := range hdrs {
		if err := w.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		if h.Typeflag == tar.TypeReg {
			if _, err := w.Write([]byte("x")); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return &b
}

func names(hdrs []*tar.Header) []string {
	var out []string
	for _, h := range hdrs {
		out = append(out, h.Name)
	}
	return out
}

// makeDirs は、置き先 dst と、その外のディレクトリ out を、base の中に作る。
func makeDirs(t *testing.T) (base, dst, out string) {
	t.Helper()
	base = t.TempDir()
	dst, out = filepath.Join(base, "dst"), filepath.Join(base, "out")
	for _, d := range []string{dst, out} {
		if err := os.Mkdir(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return base, dst, out
}

func symlink(t *testing.T, to, name string) {
	t.Helper()
	if err := os.Symlink(to, name); err != nil {
		t.Fatal(err)
	}
}

func exists(p string) bool {
	_, err := os.Lstat(p)
	return err == nil
}

func list(t *testing.T, dir string) []string {
	t.Helper()
	es, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	out := []string{}
	for _, e := range es {
		out = append(out, e.Name())
	}
	return out
}

func TestAC_0005_12_Same(t *testing.T) {
	for _, hdrs := range [][]*tar.Header{
		{dirEntry("d/"), fileEntry("d/a"), hardLink("d/h", "d/a"), fileEntry("d/b")},
		{hardLink("d/h", "d/a"), fileEntry("d/a"), fileEntry("d/b")},
	} {
		_, dst, _ := makeDirs(t)
		_, st, err := Disk{}.Unpack(makeTar(t, hdrs...), dst, false)
		if err != nil {
			t.Fatalf("%v: %v", names(hdrs), err)
		}
		got := list(t, filepath.Join(dst, "d"))
		t.Logf("実際: %v（d/h がハードリンク）で置かれたもの=%v、ファイルの数=%d", names(hdrs), got, st.Files)
		if len(got) != 2 || got[0] != "a" || got[1] != "b" || st.Files != 2 {
			t.Errorf("%v: %v %+v", names(hdrs), got, st)
		}
	}
	_, dst, _ := makeDirs(t)
	_, _, err := Disk{}.Unpack(makeTar(t), dst, false)
	t.Logf("実際: 中身の無い tar の誤り=%v", err)
	if err == nil {
		t.Error("中身の無い tar が誤りにならない")
	}
}

func TestAC_0005_18_Inside(t *testing.T) {
	abs := filepath.Join(t.TempDir(), "abs")
	for _, c := range []struct {
		name string
		hdrs []*tar.Header
	}{
		{"../x", []*tar.Header{fileEntry("../x")}},
		{"a/../../x", []*tar.Header{fileEntry("a/../../x")}},
		{"絶対パス", []*tar.Header{fileEntry(abs)}},
		{".", []*tar.Header{fileEntry(".")}},
		{"a/..", []*tar.Header{fileEntry("a/..")}},
		{"a と b", []*tar.Header{fileEntry("a"), fileEntry("b")}},
		{"d/x と e/y", []*tar.Header{dirEntry("d/"), fileEntry("d/x"), fileEntry("e/y")}},
	} {
		for _, force := range []bool{false, true} {
			base, dst, out := makeDirs(t)
			_, _, err := Disk{}.Unpack(makeTar(t, c.hdrs...), dst, domain.Overwrite(force))
			t.Logf("実際: %s（上書き %v）の誤り=%v、置き先の外=%v と out の中 %v", c.name, force, err != nil, list(t, base), list(t, out))
			if err == nil {
				t.Errorf("%s（上書き %v）が誤りにならない", c.name, force)
			}
			if len(list(t, base)) != 2 || len(list(t, out)) != 0 || exists(abs) {
				t.Errorf("%s（上書き %v）で、置き先の外に書かれた", c.name, force)
			}
		}
	}
}

func TestAC_0005_19_Inside(t *testing.T) {
	for _, hdrs := range [][]*tar.Header{{dirEntry("d/"), fileEntry("d/x")}, {fileEntry("d/x")}} {
		for _, relative := range []bool{false, true} {
			_, dst, out := makeDirs(t)
			to := out
			if relative {
				to = "../out"
			}
			symlink(t, to, filepath.Join(dst, "d"))
			_, _, err := Disk{}.Unpack(makeTar(t, hdrs...), dst, true)
			t.Logf("実際: %v（リンク先が相対 %v）の誤り=%v、外のディレクトリの中身=%v", names(hdrs), relative, err != nil, list(t, out))
			if err == nil {
				t.Errorf("%v（リンク先が相対 %v）が誤りにならない", names(hdrs), relative)
			}
			if len(list(t, out)) != 0 {
				t.Errorf("%v（リンク先が相対 %v）で、外のディレクトリに書かれた", names(hdrs), relative)
			}
		}
	}
}

func TestAC_0005_20_Inside(t *testing.T) {
	_, dst, _ := makeDirs(t)
	p, _, err := Disk{}.Unpack(makeTar(t, fileEntry("d/../e")), dst, false)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("実際: 置かれたもの=%v", list(t, dst))
	if p != filepath.Join(dst, "e") || !exists(p) {
		t.Errorf("e として置かれない: %s", p)
	}
}

func TestAC_0005_21_Inside(t *testing.T) {
	// ディレクトリの項目がある tar と、無い tar
	for _, withDir := range []bool{true, false} {
		entries := func(dir string) *bytes.Buffer {
			if withDir {
				return makeTar(t, dirEntry(dir+"/"), fileEntry(dir+"/x"))
			}
			return makeTar(t, fileEntry(dir+"/x"))
		}
		_, dst, _ := makeDirs(t)
		r := filepath.Join(dst, "r")
		if err := os.Mkdir(r, 0o755); err != nil {
			t.Fatal(err)
		}
		symlink(t, "r", filepath.Join(dst, "d"))
		symlink(t, r, filepath.Join(dst, "e"))

		_, _, err := Disk{}.Unpack(entries("e"), dst, true)
		t.Logf("実際: 絶対パスのリンク e（ディレクトリの項目 %v）の誤り=%v、r の中身=%v", withDir, err != nil, list(t, r))
		if err == nil || len(list(t, r)) != 0 {
			t.Errorf("絶対パスのリンク e（ディレクトリの項目 %v）が誤りにならない: %v", withDir, err)
		}
		_, _, err = Disk{}.Unpack(entries("d"), dst, true)
		t.Logf("実際: 相対のリンク d（ディレクトリの項目 %v）の誤り=%v、r の中身=%v", withDir, err != nil, list(t, r))
		if err != nil || !exists(filepath.Join(r, "x")) {
			t.Errorf("相対のリンク d（ディレクトリの項目 %v）で r/x に置かれない: %v", withDir, err)
		}
	}
}
