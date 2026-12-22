package infra

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/perorin0418/naisen/internal/selfupdate/app"
)

func makeTarGz(t *testing.T, dir, bin string, content []byte) []byte {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, f := range []struct {
		name string
		data []byte
	}{{dir + "/README.md", []byte("readme")}, {dir + "/" + bin, content}} {
		if err := tw.WriteHeader(&tar.Header{Name: f.name, Mode: 0o755, Size: int64(len(f.data)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		tw.Write(f.data)
	}
	tw.Close()
	gz.Close()
	return buf.Bytes()
}

func makeZip(t *testing.T, dir, bin string, content []byte) []byte {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, data := range map[string][]byte{dir + "/README.md": []byte("readme"), dir + "/" + bin: content} {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		w.Write(data)
	}
	zw.Close()
	return buf.Bytes()
}

func TestExtractBinary(t *testing.T) {
	want := []byte("new binary")
	got, err := Archive{}.Extract("naisen_0.2.0_linux_amd64.tar.gz", makeTarGz(t, "naisen_0.2.0_linux_amd64", "naisen", want))
	if err != nil || !bytes.Equal(got, want) {
		t.Errorf("tar.gz: %q, %v", got, err)
	}
	got, err = Archive{}.Extract("naisen_0.2.0_windows_amd64.zip", makeZip(t, "naisen_0.2.0_windows_amd64", "naisen.exe", want))
	if err != nil || !bytes.Equal(got, want) {
		t.Errorf("zip: %q, %v", got, err)
	}
}

// TestSelfUpdateFromServer は、手元の HTTP サーバーをリリースに見立てて、取得・照合・置き換えまでを通す。
func TestSelfUpdateFromServer(t *testing.T) {
	want := []byte("naisen v0.2.0 binary")
	dir := fmt.Sprintf("naisen_0.2.0_%s_%s", runtime.GOOS, runtime.GOARCH)
	asset, data := dir+".tar.gz", makeTarGz(t, dir, "naisen", want)
	if runtime.GOOS == "windows" {
		asset, data = dir+".zip", makeZip(t, dir, "naisen.exe", want)
	}
	sum := sha256.Sum256(data)
	checksums := fmt.Sprintf("%x  %s\n", sum, asset)

	mux := http.NewServeMux()
	mux.HandleFunc("/latest/download/checksums.txt", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(checksums)) })
	mux.HandleFunc("/download/v0.2.0/"+asset, func(w http.ResponseWriter, r *http.Request) { w.Write(data) })
	srv := httptest.NewServer(mux)
	defer srv.Close()

	exe := filepath.Join(t.TempDir(), "naisen")
	if err := os.WriteFile(exe, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("NAISEN_RELEASE_URL", srv.URL)
	u := &app.SelfUpdate{
		Source: NewHTTP("v0.1.0"), Archive: Archive{}, Executable: fakeExecutable{exe: exe},
		GOOS: runtime.GOOS, GOARCH: runtime.GOARCH, Fetching: func(string) {},
	}
	r, err := u.Do(context.Background(), app.Options{Current: "v0.1.0"})
	if err != nil || !r.Replaced || r.Release != "v0.2.0" || r.Exe != exe {
		t.Fatalf("更新できない: %+v %v", r, err)
	}
	got, _ := os.ReadFile(exe)
	if !bytes.Equal(got, want) {
		t.Errorf("置き換え後: %q", got)
	}
	if st, _ := os.Stat(exe); runtime.GOOS != "windows" && st.Mode().Perm()&0o111 == 0 {
		t.Errorf("実行権限がない: %v", st.Mode())
	}
	files := 1
	if runtime.GOOS == "windows" { // 今までの exe は .old に退けてあり、次の起動で消える
		if old, _ := os.ReadFile(exe + ".old"); string(old) != "old" {
			t.Errorf("退けたファイル: %q", old)
		}
		files = 2
	}
	if entries, _ := os.ReadDir(filepath.Dir(exe)); len(entries) != files {
		t.Errorf("一時ファイルが残っている: %v", entries)
	}

	// 中身が checksums.txt と合わなければ置き換えない
	checksums = fmt.Sprintf("%x  %s\n", make([]byte, sha256.Size), asset)
	if _, err := u.Do(context.Background(), app.Options{Current: "v0.1.0"}); err == nil {
		t.Error("SHA-256 が合わないのにエラーにならない")
	}
}

// fakeExecutable は、決めた場所のファイルを、実行中の naisen に見立てる。
type fakeExecutable struct {
	Executable
	exe string
}

func (f fakeExecutable) Path() (string, error) { return f.exe, nil }
