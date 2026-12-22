// Package e2e は、ビルドした naisen を動かして、電話・実行・受け渡し・転送・gui・更新を通しで確かめる。
// 受入基準のテスト（test/acceptance。Linux だけ）と違い、Windows と macOS でも動く。
package e2e

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

const onWindows = runtime.GOOS == "windows"

var bin string // ビルドした naisen（版は v0.1.0）

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "nb")
	if err != nil {
		panic(err)
	}
	bin = filepath.Join(dir, exeName("naisen"))
	if err := build(bin, "v0.1.0"); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

func exeName(name string) string {
	if onWindows {
		return name + ".exe"
	}
	return name
}

func build(to, version string) error {
	out, err := exec.Command("go", "build", "-buildvcs=false", "-ldflags", "-X main.version="+version, "-o", to, "../../cmd/naisen").CombinedOutput()
	if err != nil {
		return fmt.Errorf("naisen をビルドできません: %v\n%s", err, out)
	}
	return nil
}

// screen は、動いているプロセスの出力をためる。
type screen struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (s *screen) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.buf.Write(p)
}

func (s *screen) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.buf.String()
}

func (s *screen) wait(t *testing.T, pattern string) []string {
	t.Helper()
	re := regexp.MustCompile(pattern)
	var m []string
	until(t, func() bool { m = re.FindStringSubmatch(s.String()); return m != nil },
		func() string { return fmt.Sprintf("「%s」が出ない: %s", pattern, s) })
	return m
}

func until(t *testing.T, ok func() bool, message func() string) {
	t.Helper()
	for end := time.Now().Add(20 * time.Second); !ok(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal(message())
		}
	}
}

// side は電話の片側。作業ディレクトリと制御ソケットの置き場を、側ごとに分ける。
type side struct {
	dir string
	env []string
}

func newSide(t *testing.T, env ...string) *side {
	t.Helper()
	base, err := os.MkdirTemp("", "ns") // 制御ソケットのパスには長さの上限があるので、短くする
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(base) })
	s := &side{dir: filepath.Join(base, "w"), env: []string{"NAISEN_SOCK_DIR=" + filepath.Join(base, "s")}}
	if err := os.Mkdir(s.dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, v := range os.Environ() {
		if !strings.HasPrefix(v, "NAISEN_") {
			s.env = append(s.env, v)
		}
	}
	s.env = append(s.env, env...)
	return s
}

func (s *side) command(name string, args ...string) *exec.Cmd {
	c := exec.Command(name, args...)
	c.Dir, c.Env = s.dir, s.env
	return c
}

// process は動かしたままの naisen。
type process struct {
	cmd    *exec.Cmd
	screen *screen
	done   chan struct{}
}

func start(t *testing.T, c *exec.Cmd) *process {
	t.Helper()
	p := &process{cmd: c, screen: &screen{}, done: make(chan struct{})}
	c.Stdout, c.Stderr = p.screen, p.screen
	c.WaitDelay = 5 * time.Second // 残った子のプロセスが出力を握っていても、待ち続けない
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	go func() { _ = c.Wait(); close(p.done) }()
	t.Cleanup(func() { kill(c); <-p.done })
	return p
}

func (p *process) exit(t *testing.T) int {
	t.Helper()
	select {
	case <-p.done:
	case <-time.After(20 * time.Second):
		t.Fatalf("終わらない: %s", p.screen)
	}
	return p.cmd.ProcessState.ExitCode()
}

type result struct {
	code     int
	out, err string
}

// run は naisen を 1 回動かして、終わるのを待つ。
func (s *side) run(t *testing.T, stdin string, args ...string) result {
	t.Helper()
	return finish(t, s.command(bin, args...), stdin)
}

func finish(t *testing.T, c *exec.Cmd, stdin string) result {
	t.Helper()
	var out, errOut bytes.Buffer
	c.Stdin, c.Stdout, c.Stderr = strings.NewReader(stdin), &out, &errOut
	c.WaitDelay = 5 * time.Second
	timer := time.AfterFunc(60*time.Second, func() { _ = c.Process.Kill() })
	defer timer.Stop()
	err := c.Run()
	var ee *exec.ExitError
	if err != nil && !errors.As(err, &ee) {
		t.Fatal(err)
	}
	r := result{c.ProcessState.ExitCode(), strings.ReplaceAll(out.String(), "\r\n", "\n"), errOut.String()}
	t.Logf("実際: %q → 終了コード=%d、標準出力=%.300q、標準エラー=%.300q", c.Args[1:], r.code, r.out, r.err)
	return r
}

func (r result) want(t *testing.T, code int, out string) {
	t.Helper()
	if r.code != code || r.out != out {
		t.Fatalf("終了コード %d・標準出力 %q のはずが、%d・%q（標準エラー %q）", code, out, r.code, r.out, r.err)
	}
}

func (r result) ok(t *testing.T) result {
	t.Helper()
	if r.code != 0 {
		t.Fatalf("失敗した: %d %q %q", r.code, r.out, r.err)
	}
	return r
}

// call は、--auto の内線 host と、そこにかけた発信側 caller。caller.run(t, "", "run", …) のコマンドは host で動く。
type call struct {
	host, caller       *side
	hostPhone, calling *process
}

func connect(t *testing.T, hostEnv []string, listenArgs ...string) *call {
	t.Helper()
	c := &call{host: newSide(t, hostEnv...), caller: newSide(t)}
	c.hostPhone = start(t, c.host.command(bin, append([]string{"--auto", "--bind", "127.0.0.1"}, listenArgs...)...))
	c.dial(t)
	return c
}

func (c *call) dial(t *testing.T) {
	t.Helper()
	number := c.hostPhone.screen.wait(t, `あなたの番号は (\d+)`)[1]
	c.calling = start(t, c.caller.command(bin, "call", number+"@127.0.0.1"))
	c.calling.screen.wait(t, "通話を始めました")
	c.hostPhone.screen.wait(t, "通話を始めました")
}

func write(t *testing.T, p string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func same(t *testing.T, p string, want []byte) {
	t.Helper()
	got, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("%s の中身が違う（%d バイト。%d バイトのはず）", p, len(got), len(want))
	}
}

// data は 0〜255 のすべてのバイトを含む 3 MiB のデータ。
var data = func() []byte {
	b := make([]byte, 3<<20)
	for i := range b {
		b[i] = byte(i ^ i>>8)
	}
	return b
}()

func TestRun(t *testing.T) {
	t.Parallel()
	c := connect(t, nil)
	c.caller.run(t, "", "run", "echo", "hello").want(t, 0, "hello\n")
	c.caller.run(t, "", "run", "exit", "7").want(t, 7, "")
	number := "cat -n | tr -d ' ' | tr '\\t' :"
	if onWindows { // sort は、短い入力を UTF-16 と読み違えるので使わない
		number = `findstr /n "^"`
	}
	c.caller.run(t, "b\na\n", "run", number).want(t, 0, "1:b\n2:a\n")
	if r := c.caller.run(t, "", "run", "echo out&& echo err>&2"); r.code != 0 || r.out != "out\n" || strings.TrimSpace(r.err) != "err" {
		t.Fatalf("標準出力と標準エラーが分かれない: %+v", r)
	}
	// 作業ディレクトリは、相手の naisen を起動したディレクトリが基準。-C で変えられる
	write(t, filepath.Join(c.host.dir, "sub", "in-sub.txt"), nil)
	list := "ls"
	if onWindows {
		list = "dir /b"
	}
	c.caller.run(t, "", "run", list).want(t, 0, "sub\n")
	c.caller.run(t, "", "run", "-C", "sub", list).want(t, 0, "in-sub.txt\n")
	// 引用符と空白は、書いたとおりに相手のシェルに渡る
	write(t, filepath.Join(c.host.dir, "a b.txt"), []byte("spaced\n"))
	show := `cat "a b.txt"`
	if onWindows {
		show = `type "a b.txt"`
	}
	c.caller.run(t, "", "run", show).want(t, 0, "spaced\n")
	if r := c.caller.run(t, "", "run", "naisen-no-such-command"); r.code == 0 {
		t.Fatalf("無いコマンドが成功した: %+v", r)
	}
}

// 頼む側の Ctrl-C で、相手側のコマンドを止めて 130 で終わる。
func TestRunInterrupt(t *testing.T) {
	t.Parallel()
	c := connect(t, nil)
	command := "echo started; exec sleep 60"
	if onWindows {
		command = "echo started& ping -n 60 127.0.0.1 >nul"
	}
	cmd := c.caller.command(bin, "run", "-n", command)
	interruptible(cmd)
	p := start(t, cmd)
	p.screen.wait(t, "started")
	if err := interrupt(cmd); err != nil {
		t.Fatal(err)
	}
	code := p.exit(t)
	t.Logf("実際: 終了コード=%d、画面=%q", code, p.screen)
	if code != 130 {
		t.Fatalf("終了コード 130 のはずが %d", code)
	}
	c.caller.run(t, "", "run", "echo", "alive").want(t, 0, "alive\n") // 通話は続いている
}

func TestShell(t *testing.T) {
	t.Parallel()
	if !onWindows {
		t.Skip("PowerShell を使う Windows の確かめ")
	}
	c := connect(t, []string{"NAISEN_SHELL=powershell -NoProfile -Command"})
	c.caller.run(t, "", "run", "Write-Output (1+2)").want(t, 0, "3\n")
	c.caller.run(t, "", "run", "exit 5").want(t, 5, "")
}

// 日本語の Windows と同じコードページ（932）のコンソールで動く内線からも、出力が UTF-8 で届く。
func TestCodePage932(t *testing.T) {
	t.Parallel()
	if !onWindows {
		t.Skip("コードページのある Windows の確かめ")
	}
	c := &call{host: newSide(t), caller: newSide(t)}
	write(t, filepath.Join(c.host.dir, "sjis.txt"), []byte("\x93\xfa\x96\x7b\x8c\xea\x83\x5c\r\n")) // 「日本語ソ」
	write(t, filepath.Join(c.host.dir, "utf8.txt"), []byte("日本語ソ\r\n"))
	write(t, filepath.Join(c.host.dir, "phone.cmd"), []byte("@chcp 932\r\n@\""+bin+"\" --auto --bind 127.0.0.1\r\n"))
	c.hostPhone = start(t, c.host.command("cmd", "/C", "phone.cmd"))
	c.dial(t)
	defer c.host.run(t, "", "hangup")
	if r := c.caller.run(t, "", "run", "chcp").ok(t); !strings.Contains(r.out, "932") {
		t.Fatalf("コードページが 932 にならない: %q", r.out)
	}
	c.caller.run(t, "", "run", "type sjis.txt").want(t, 0, "日本語ソ\n")
	c.caller.run(t, "", "run", "type utf8.txt").want(t, 0, "日本語ソ\n")
}

func TestLimit(t *testing.T) {
	t.Parallel()
	c := connect(t, nil, "--allow", "run,get", "--allow-cmd", "hostname")
	c.caller.run(t, "", "run", "hostname").ok(t)
	if onWindows { // Windows は、大文字と小文字と末尾の .exe を区別しない
		c.caller.run(t, "", "run", "HOSTNAME.EXE").ok(t)
	}
	c.caller.run(t, "", "run", "whoami").want(t, 126, "")
	c.caller.run(t, "", "run", "hostname & whoami").want(t, 126, "")
	write(t, filepath.Join(c.caller.dir, "x.txt"), []byte("x"))
	c.caller.run(t, "", "send", "x.txt").want(t, 1, "")
	if _, err := os.Stat(filepath.Join(c.host.dir, "x.txt")); err == nil {
		t.Fatal("許していない send で置かれた")
	}
}

func TestTransfer(t *testing.T) {
	t.Parallel()
	c := connect(t, nil)
	small, name := []byte("こんにちは\n"), filepath.Join("d", "日本語 フォルダー", "メモ.txt")
	write(t, filepath.Join(c.caller.dir, "big.bin"), data)
	write(t, filepath.Join(c.caller.dir, name), small)

	c.caller.run(t, "", "send", "big.bin").ok(t)
	same(t, filepath.Join(c.host.dir, "big.bin"), data)
	c.caller.run(t, "", "send", "d", "sent").ok(t)
	c.caller.run(t, "", "get", "sent", "back").ok(t)
	var found []string
	for _, root := range []string{c.host.dir, filepath.Join(c.caller.dir, "back")} {
		_ = filepath.WalkDir(root, func(p string, _ os.DirEntry, _ error) error {
			if filepath.Base(p) == "メモ.txt" {
				same(t, p, small)
				found = append(found, p)
			}
			return nil
		})
	}
	if len(found) != 2 {
		t.Fatalf("フォルダーが往復しない: %q", found)
	}

	// 既にあれば上書きしない。-f なら上書きする
	write(t, filepath.Join(c.host.dir, "big.bin"), []byte("old"))
	c.caller.run(t, "", "send", "big.bin").want(t, 1, "")
	same(t, filepath.Join(c.host.dir, "big.bin"), []byte("old"))
	c.caller.run(t, "", "send", "-f", "big.bin").ok(t)
	same(t, filepath.Join(c.host.dir, "big.bin"), data)

	// 絶対パス（Windows ではドライブと \ の付いたパス）でも受け取れる
	c.caller.run(t, "", "get", filepath.Join(c.host.dir, "big.bin"), "abs.bin").ok(t)
	same(t, filepath.Join(c.caller.dir, "abs.bin"), data)

	var l struct {
		Path, Sep string
		Entries   []struct {
			Name string
			Dir  bool
			Size int64
		}
	}
	if err := json.Unmarshal([]byte(c.caller.run(t, "", "ls", "--json").ok(t).out), &l); err != nil {
		t.Fatal(err)
	}
	if l.Sep != string(filepath.Separator) || !filepath.IsAbs(l.Path) || len(l.Entries) != 2 ||
		!l.Entries[0].Dir || l.Entries[1].Name != "big.bin" || l.Entries[1].Size != int64(len(data)) {
		t.Fatalf("一覧が違う: %+v", l)
	}
}

func TestForward(t *testing.T) {
	t.Parallel()
	c := connect(t, nil)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(data) }))
	defer srv.Close()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	_, port, _ := net.SplitHostPort(l.Addr().String())
	l.Close()
	_, target, _ := net.SplitHostPort(srv.Listener.Addr().String())
	p := start(t, c.caller.command(bin, "forward", port, target))
	client := &http.Client{Timeout: 20 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}}
	var got []byte
	until(t, func() bool {
		r, err := client.Get("http://127.0.0.1:" + port)
		if err != nil {
			return false
		}
		defer r.Body.Close()
		got, err = io.ReadAll(r.Body)
		return err == nil
	}, func() string { return "転送でつながらない: " + p.screen.String() })
	t.Logf("実際: 転送で届いたバイト数=%d", len(got))
	if !bytes.Equal(got, data) {
		t.Fatalf("転送で届いた中身が違う（%d バイト）", len(got))
	}
}

func TestStatusAndHangup(t *testing.T) {
	t.Parallel()
	c := connect(t, nil)
	if r := c.host.run(t, "", "status").ok(t); !strings.Contains(r.out, "通話中") {
		t.Fatalf("通話中と出ない: %q", r.out)
	}
	c.host.run(t, "", "hangup").ok(t)
	c.calling.exit(t)
	if r := c.caller.run(t, "", "run", "echo", "x"); r.code != 255 {
		t.Fatalf("切れた後の run は 255 のはず: %+v", r)
	}
	c.dial(t) // 内線は待ち続けていて、もう一度かけられる
	c.caller.run(t, "", "run", "echo", "again").want(t, 0, "again\n")
}

func TestGui(t *testing.T) {
	t.Parallel()
	c := connect(t, nil)
	p := start(t, c.caller.command(bin, "gui", "--no-open"))
	u, err := url.Parse(p.screen.wait(t, `(http://127\.0\.0\.1:\d+/\?t=\w+)`)[1])
	if err != nil {
		t.Fatal(err)
	}
	token := u.Query().Get("t")
	client := &http.Client{Timeout: 20 * time.Second}
	request := func(method, path, token string, q url.Values, contentType string, body io.Reader) (int, []byte) {
		t.Helper()
		if q == nil {
			q = url.Values{}
		}
		q.Set("t", token)
		req, _ := http.NewRequest(method, "http://"+u.Host+path+"?"+q.Encode(), body)
		if contentType != "" {
			req.Header.Set("Content-Type", contentType)
		}
		r, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer r.Body.Close()
		b, err := io.ReadAll(r.Body)
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("実際: %s %s → %d、%.200q", method, path, r.StatusCode, b)
		return r.StatusCode, b
	}
	must := func(code int, b []byte) []byte {
		t.Helper()
		if code != 200 {
			t.Fatalf("%d %s", code, b)
		}
		return b
	}

	if b := must(request("GET", "/", token, nil, "", nil)); !bytes.Contains(b, []byte("<html")) {
		t.Fatal("画面が返らない")
	}
	if code, _ := request("GET", "/api/status", "wrong", nil, "", nil); code != 403 {
		t.Fatalf("違うトークンで %d", code)
	}
	if b := must(request("GET", "/api/status", token, nil, "", nil)); !bytes.Contains(b, []byte(`"inCall":true`)) {
		t.Fatalf("通話中にならない: %s", b)
	}

	// ウィンドウへのドロップ
	var form bytes.Buffer
	mw := multipart.NewWriter(&form)
	w, _ := mw.CreateFormFile("f:"+url.PathEscape("画像/a b.bin"), "x")
	_, _ = w.Write(data)
	mw.Close()
	must(request("POST", "/api/upload", token, url.Values{"dir": {c.host.dir}}, mw.FormDataContentType(), &form))
	same(t, filepath.Join(c.host.dir, "画像", "a b.bin"), data)
	if b := must(request("GET", "/api/ls", token, url.Values{"path": {"画像"}}, "", nil)); !bytes.Contains(b, []byte(`"a b.bin"`)) {
		t.Fatalf("一覧に出ない: %s", b)
	}

	// 左右のペーンの間の受け渡しと、ウィンドウの外への受け取り
	write(t, filepath.Join(c.caller.dir, "left.txt"), []byte("left"))
	must(request("POST", "/api/put", token, url.Values{"path": {filepath.Join(c.caller.dir, "left.txt")}, "dir": {c.host.dir}}, "", nil))
	same(t, filepath.Join(c.host.dir, "left.txt"), []byte("left"))
	must(request("POST", "/api/get", token, url.Values{"path": {filepath.Join(c.host.dir, "画像")}, "dir": {c.caller.dir}}, "", nil))
	same(t, filepath.Join(c.caller.dir, "画像", "a b.bin"), data)
	remote := url.Values{"path": {filepath.Join(c.host.dir, "画像", "a b.bin")}}
	if b := must(request("GET", "/api/download/x", token, remote, "", nil)); !bytes.Equal(b, data) {
		t.Fatalf("受け取った中身が違う（%d バイト）", len(b))
	}

	must(request("POST", "/api/bye", token, nil, "", nil)) // ウィンドウを閉じると終わる
	if code := p.exit(t); code != 0 {
		t.Fatalf("gui の終了コード %d", code)
	}
}

// 手元の HTTP サーバーをリリースに見立てて、動いている naisen の実行ファイルを新しい版に置き換える。
func TestSelfUpdate(t *testing.T) {
	t.Parallel()
	s := newSide(t)
	exe, next := filepath.Join(s.dir, exeName("naisen")), filepath.Join(t.TempDir(), exeName("naisen"))
	old, err := os.ReadFile(bin)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(exe, old, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := build(next, "v0.2.0"); err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(next)
	if err != nil {
		t.Fatal(err)
	}
	asset, body := release(t, "0.2.0", content)
	mux := http.NewServeMux()
	mux.HandleFunc("/latest/download/checksums.txt", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, "%x  %s\n", sha256.Sum256(body), asset)
	})
	mux.HandleFunc("/download/v0.2.0/"+asset, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(body) })
	srv := httptest.NewServer(mux)
	defer srv.Close()
	s.env = append(s.env, "NAISEN_RELEASE_URL="+srv.URL)

	phone := start(t, s.command(exe, "--auto", "--bind", "127.0.0.1")) // 使用中の実行ファイルでも置き換えられる
	phone.screen.wait(t, "あなたの番号は")
	finish(t, s.command(exe, "version"), "").want(t, 0, "naisen v0.1.0\n")
	if r := finish(t, s.command(exe, "self-update", "--check"), ""); r.code != 1 {
		t.Fatalf("新しい版があるときの --check は 1 のはず: %+v", r)
	}
	finish(t, s.command(exe, "self-update"), "").ok(t)
	finish(t, s.command(exe, "version"), "").want(t, 0, "naisen v0.2.0\n")
	same(t, exe, content)

	// Windows で退けた .old は、使われなくなった後の起動で消える
	_ = phone.cmd.Process.Kill()
	<-phone.done
	finish(t, s.command(exe, "version"), "").ok(t)
	entries, _ := os.ReadDir(s.dir)
	if len(entries) != 1 {
		t.Fatalf("置き換えの後に残っているファイルがある: %v", entries)
	}
}

// release は、リリースと同じ形の配布ファイルを作る。
func release(t *testing.T, version string, content []byte) (name string, body []byte) {
	t.Helper()
	dir := fmt.Sprintf("naisen_%s_%s_%s", version, runtime.GOOS, runtime.GOARCH)
	var buf bytes.Buffer
	var err error
	if onWindows {
		name = dir + ".zip"
		zw := zip.NewWriter(&buf)
		var w io.Writer
		if w, err = zw.Create(dir + "/naisen.exe"); err == nil {
			_, err = w.Write(content)
		}
		err = errors.Join(err, zw.Close())
	} else {
		name = dir + ".tar.gz"
		gz := gzip.NewWriter(&buf)
		tw := tar.NewWriter(gz)
		err = tw.WriteHeader(&tar.Header{Name: dir + "/naisen", Mode: 0o755, Size: int64(len(content)), Typeflag: tar.TypeReg})
		_, werr := tw.Write(content)
		err = errors.Join(err, werr, tw.Close(), gz.Close())
	}
	if err != nil {
		t.Fatal(err)
	}
	return name, buf.Bytes()
}
