package main

import (
	"bytes"
	"crypto/sha256"
	"io"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	filetransferapp "github.com/perorin0418/naisen/internal/filetransfer/app"
	transferinfra "github.com/perorin0418/naisen/internal/filetransfer/infra"
	lineapp "github.com/perorin0418/naisen/internal/line/app"
	permission "github.com/perorin0418/naisen/internal/permission/app"
	forwardapp "github.com/perorin0418/naisen/internal/portforward/app"
	execapp "github.com/perorin0418/naisen/internal/remoteexec/app"
	transport "github.com/perorin0418/naisen/internal/transport/domain"
	transportinfra "github.com/perorin0418/naisen/internal/transport/infra"
)

// 入口の組み立て（newHandlers）を使い、2つの電話の間の通話を通すテスト。

// testCall は通話の片方の側。相手に許すことと作業ディレクトリを、通話の途中で変えられる。
type testCall struct {
	call *lineapp.OnCall
	mux  *transportinfra.Mux

	mu       sync.Mutex
	judge    *permission.Judge
	cwd      string
	handlers map[string]transportinfra.Handler
}

func (c *testCall) set(judge *permission.Judge, cwd string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.judge, c.cwd, c.handlers = judge, cwd, newHandlers(judge, cwd)
	c.call.Judge = judge
}

func (c *testCall) dir(cwd string) { c.set(c.judge, cwd) }

func (c *testCall) allow(allow string, cmds []string) error {
	j, err := permission.NewJudge(allow, cmds, runtime.GOOS == "windows")
	if err == nil {
		c.set(j, c.cwd)
	}
	return err
}

// request は、この側から新しい流れを始める（対話プロンプトと同じ net.Pipe）。
func (c *testCall) request() *transport.Stream {
	a, b := net.Pipe()
	go func() {
		if r, err := transportinfra.ReadRequest(b); err == nil {
			c.mux.Relay(r)
		}
	}()
	return transportinfra.NewRequest(a)
}

func newTestCall(t *testing.T, conn net.Conn, caller bool) *testCall {
	t.Helper()
	c := &testCall{call: &lineapp.OnCall{Caller: caller}}
	if err := c.allow("", nil); err != nil {
		t.Fatal(err)
	}
	cwd, _ := os.Getwd()
	c.dir(cwd)
	table := map[string]transportinfra.Handler{}
	for op := range c.handlers {
		table[op] = func(st *transport.Stream) {
			c.mu.Lock()
			h := c.handlers[op]
			c.mu.Unlock()
			h(st)
		}
	}
	c.mux = transportinfra.NewMux(conn, caller, c.call, table)
	go c.mux.Run()
	t.Cleanup(c.mux.Hangup)
	return c
}

// pair はローカルの TCP でつないだ、通話の両側を返す。
func pair(t *testing.T) (host, caller *testCall, err error) {
	t.Helper()
	a, b := tcpPair(t)
	return newTestCall(t, a, false), newTestCall(t, b, true), nil
}

func runOn(c *testCall, command, dir string, stdin io.Reader, stdout, stderr io.Writer, cancel <-chan struct{}) (int, error) {
	r := execapp.Request{Command: command, Dir: dir, Stdin: stdin, Stdout: stdout, Stderr: stderr, Cancel: cancel}
	code, err := r.Do(c.request())
	return int(code), err
}

var testFiles = filetransferapp.Client{Files: transferinfra.Disk{}}

func sendOn(c *testCall, local, remote string, force bool, cancel <-chan struct{}) (filetransferapp.Result, error) {
	return testFiles.Send(c.request(), local, remote, force, cancel)
}

func getOn(c *testCall, remote, local string, force bool, cancel <-chan struct{}) (filetransferapp.Result, error) {
	return testFiles.Get(c.request(), remote, local, force, cancel)
}

func forwardOn(c *testCall, conn net.Conn, target string) error {
	return forwardapp.Forward{Target: target}.Do(c.request(), conn)
}

// okLine は echo ok の出力（Windows の cmd は改行が CR LF）。
var okLine = map[bool]string{false: "ok\n", true: "ok\r\n"}[runtime.GOOS == "windows"]

// blockingWriter は release が閉じられるまで書き込みを止める（読むのが遅い依頼した側）。
type blockingWriter struct {
	release chan struct{}
	mu      sync.Mutex
	n       int
}

func (w *blockingWriter) Write(p []byte) (int, error) {
	<-w.release
	w.mu.Lock()
	w.n += len(p)
	w.mu.Unlock()
	return len(p), nil
}

// 1つの依頼の受け手が遅くても、ほかの依頼（同じ向き・逆向き）は止まらない。
func TestSlowReaderDoesNotBlockOthers(t *testing.T) {
	host, caller, err := pair(t)
	if err != nil {
		t.Fatal(err)
	}
	const size = 50 << 20
	slow := &blockingWriter{release: make(chan struct{})}
	type res struct {
		code int
		err  error
	}
	slowDone := make(chan res, 1)
	go func() {
		code, err := runOn(caller, "head -c 52428800 /dev/zero", "", nil, slow, io.Discard, nil)
		slowDone <- res{code, err}
	}()
	time.Sleep(500 * time.Millisecond) // 遅い依頼の枠が尽きるまで

	for name, s := range map[string]*testCall{"同じ向き": caller, "逆向き": host} {
		done := make(chan string, 1)
		go func() {
			var out bytes.Buffer
			_, _ = runOn(s, "echo ok", "", nil, &out, io.Discard, nil)
			done <- out.String()
		}()
		select {
		case got := <-done:
			if got != okLine {
				t.Fatalf("%s: %q", name, got)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("%s: 遅い依頼に止められた", name)
		}
	}

	close(slow.release)
	select {
	case r := <-slowDone:
		if r.err != nil || r.code != 0 || slow.n != size {
			t.Fatalf("遅い依頼の結果: code=%d err=%v n=%d", r.code, r.err, slow.n)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("遅い依頼が終わらない")
	}
}

// infiniteReader は終わらない標準入力。
type infiniteReader struct{}

func (infiniteReader) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = 'x'
	}
	return len(p), nil
}

// 標準入力を読まないコマンドに大量に渡していても、取り消せる（取り消しがデータの後ろで止まらない）。
func TestCancelWhileStdinBlocked(t *testing.T) {
	_, caller, err := pair(t)
	if err != nil {
		t.Fatal(err)
	}
	cancel := make(chan struct{}, 1)
	go func() { time.Sleep(500 * time.Millisecond); cancel <- struct{}{} }()
	start := time.Now()
	code, _ := runOn(caller, "sleep 30", "", infiniteReader{}, io.Discard, io.Discard, cancel)
	if code != 130 || time.Since(start) > 5*time.Second {
		t.Fatalf("取り消せない: code=%d %s", code, time.Since(start))
	}
	// 通話はまだ使える
	var out bytes.Buffer
	if code, err := runOn(caller, "echo ok", "", nil, &out, io.Discard, nil); err != nil || code != 0 || out.String() != okLine {
		t.Fatalf("その後の run が通らない: %d %v %q", code, err, out.String())
	}
}

// tcpPair はローカルの TCP の接続の両端を返す（a が利用者、b を Forward に渡す）。
func tcpPair(t *testing.T) (a, b net.Conn) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	ch := make(chan net.Conn, 1)
	go func() {
		c, _ := ln.Accept()
		ch <- c
	}()
	a, err = net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	b = <-ch
	t.Cleanup(func() { a.Close(); b.Close() })
	return a, b
}

// hashServer は、受け取ったデータを終わり（EOF）まで読み、その SHA-256 を返して閉じるサーバー。
func hashServer(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				h := sha256.New()
				_, _ = io.Copy(h, c)
				_, _ = c.Write(h.Sum(nil))
			}()
		}
	}()
	return ln.Addr().String()
}

func TestForward(t *testing.T) {
	host, caller, err := pair(t)
	if err != nil {
		t.Fatal(err)
	}
	target := hashServer(t)
	data := bytes.Repeat([]byte("0123456789abcdef"), 5<<20/16)
	want := sha256.Sum256(data)

	// 両方向・片側の切断を、同時に複数本、両方の向きの通話で
	var wg sync.WaitGroup
	errs := make(chan string, 8)
	for i := 0; i < 4; i++ {
		s := caller
		if i%2 == 1 {
			s = host
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			app, fwd := tcpPair(t)
			fdone := make(chan error, 1)
			go func() { fdone <- forwardOn(s, fwd, target) }()
			go func() {
				_, _ = app.Write(data)
				_ = app.(*net.TCPConn).CloseWrite()
			}()
			got, err := io.ReadAll(app)
			if err != nil || !bytes.Equal(got, want[:]) {
				errs <- "中身が違う"
				return
			}
			app.Close()
			select {
			case err := <-fdone:
				if err != nil {
					errs <- err.Error()
				}
			case <-time.After(10 * time.Second):
				errs <- "Forward が終わらない"
			}
		}()
	}
	wg.Wait()
	close(errs)
	for e := range errs {
		t.Fatal(e)
	}
}

func TestForwardDialError(t *testing.T) {
	_, caller, err := pair(t)
	if err != nil {
		t.Fatal(err)
	}
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	addr := ln.Addr().String()
	ln.Close() // 誰も待っていないポート
	_, fwd := tcpPair(t)
	if err := forwardOn(caller, fwd, addr); err == nil || !strings.Contains(err.Error(), "つなげません") {
		t.Fatalf("つなげないことが伝わらない: %v", err)
	}
}

// 転送の利用者が読まなくても、ほかの依頼は止まらない。利用者が切れば、転送も終わる。
func TestForwardStalledReader(t *testing.T) {
	host, caller, err := pair(t)
	if err != nil {
		t.Fatal(err)
	}
	// つながると大量に送り続けるサーバー
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		_, _ = io.Copy(c, infiniteReader{})
	}()
	app, fwd := tcpPair(t)
	fdone := make(chan error, 1)
	go func() { fdone <- forwardOn(caller, fwd, ln.Addr().String()) }()
	time.Sleep(500 * time.Millisecond)

	for name, s := range map[string]*testCall{"同じ向き": caller, "逆向き": host} {
		done := make(chan string, 1)
		go func() {
			var out bytes.Buffer
			_, _ = runOn(s, "echo ok", "", nil, &out, io.Discard, nil)
			done <- out.String()
		}()
		select {
		case got := <-done:
			if got != okLine {
				t.Fatalf("%s: %q", name, got)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("%s: 読まない転送に止められた", name)
		}
	}

	app.Close()
	fwd.Close() // forward コマンドと同じく、利用者が切れたら受け付けた側も閉じる
	select {
	case <-fdone:
	case <-time.After(10 * time.Second):
		t.Fatal("利用者が切れても転送が終わらない")
	}
}

func TestRunBothWays(t *testing.T) {
	host, caller, err := pair(t)
	if err != nil {
		t.Fatal(err)
	}
	command, errLine := "cat; echo err >&2; exit 3", "err\n"
	if runtime.GOOS == "windows" {
		command, errLine = "cat& echo err>&2& exit 3", "err\r\n"
	}
	for _, s := range []*testCall{caller, host} {
		var out, errb bytes.Buffer
		code, err := runOn(s, command, "", strings.NewReader("hello\n"), &out, &errb, nil)
		if err != nil || code != 3 || out.String() != "hello\n" || errb.String() != errLine {
			t.Fatalf("code=%d err=%v out=%q stderr=%q", code, err, out.String(), errb.String())
		}
	}
}

func TestRunCancel(t *testing.T) {
	_, caller, err := pair(t)
	if err != nil {
		t.Fatal(err)
	}
	cancel := make(chan struct{}, 1)
	go func() { time.Sleep(200 * time.Millisecond); cancel <- struct{}{} }()
	start := time.Now()
	code, _ := runOn(caller, "sleep 30", "", nil, io.Discard, io.Discard, cancel)
	if code != 130 || time.Since(start) > 5*time.Second {
		t.Fatalf("取り消せない: code=%d %s", code, time.Since(start))
	}
}

func TestSendGet(t *testing.T) {
	host, caller, err := pair(t)
	if err != nil {
		t.Fatal(err)
	}
	src, hostDir := t.TempDir(), t.TempDir()
	host.dir(hostDir) // ホスト側の作業ディレクトリ
	big := bytes.Repeat([]byte("0123456789"), 100000)
	os.MkdirAll(filepath.Join(src, "d", "e"), 0o755)
	os.WriteFile(filepath.Join(src, "d", "e", "big.bin"), big, 0o644)

	r, err := sendOn(caller, filepath.Join(src, "d"), "", false, nil)
	if err != nil || r.Path != filepath.Join(hostDir, "d") {
		t.Fatalf("send: %+v %v", r, err)
	}
	got, _ := os.ReadFile(filepath.Join(hostDir, "d", "e", "big.bin"))
	if !bytes.Equal(got, big) {
		t.Fatal("中身が違う")
	}
	os.WriteFile(filepath.Join(src, "d", "huge.bin"), bytes.Repeat(big, 20), 0o644) // 送り終わる前に断られる大きさ
	if _, err := sendOn(caller, filepath.Join(src, "d"), "", false, nil); err == nil || !strings.Contains(err.Error(), "すでに") {
		t.Fatalf("上書きを拒否しない: %v", err)
	}
	if _, err := sendOn(caller, filepath.Join(src, "nothing"), "", false, nil); err == nil {
		t.Fatal("ないファイルでエラーにならない")
	}

	back := t.TempDir()
	r, err = getOn(caller, "d", filepath.Join(back, "copy"), false, nil)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	got, _ = os.ReadFile(filepath.Join(back, "copy", "e", "big.bin"))
	if !bytes.Equal(got, big) {
		t.Fatal("受け取った中身が違う")
	}
	if _, err := getOn(caller, "nothing", back, false, nil); err == nil {
		t.Fatal("相手側にないファイルでエラーにならない")
	}
	// 既存のディレクトリへは、その中に同じ名前で置く。2回目はすでにある
	if r, err := getOn(caller, "d", back, false, nil); err != nil || r.Path != filepath.Join(back, "d") {
		t.Fatalf("ディレクトリの中に置けない: %+v %v", r, err)
	}
	if _, err := getOn(caller, "d", back, false, nil); err == nil || !strings.Contains(err.Error(), "すでに") {
		t.Fatalf("受け取り側の上書きを拒否しない: %v", err)
	}
	// ホストからも受け取れる（逆向き）
	os.WriteFile(filepath.Join(src, "c.txt"), []byte("C"), 0o644)
	caller.dir(src)
	if _, err := getOn(host, "c.txt", filepath.Join(back, "c2.txt"), false, nil); err != nil {
		t.Fatal(err)
	}
	// 通話はまだ使える
	var out bytes.Buffer
	if code, err := runOn(caller, "echo ok", "", nil, &out, io.Discard, nil); err != nil || code != 0 || out.String() != okLine {
		t.Fatalf("その後の run が通らない: %d %v %q", code, err, out.String())
	}
}

func TestHangup(t *testing.T) {
	host, caller, err := pair(t)
	if err != nil {
		t.Fatal(err)
	}
	caller.mux.Hangup()
	select {
	case <-host.mux.Done():
	case <-time.After(3 * time.Second):
		t.Fatal("相手側が切れない")
	}
	if !strings.Contains(host.call.Reason(), "相手が電話を切りました") {
		t.Fatalf("理由: %s", host.call.Reason())
	}
	if _, err := runOn(host, "true", "", nil, io.Discard, io.Discard, nil); err == nil {
		t.Fatal("切れたあとも依頼できる")
	}
}

func TestList(t *testing.T) {
	host, caller, err := pair(t)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	host.dir(dir)
	os.WriteFile(filepath.Join(dir, "b.txt"), []byte("12345"), 0o644)
	os.Mkdir(filepath.Join(dir, "a"), 0o755)
	l, err := filetransferapp.List(caller.request(), "")
	if err != nil {
		t.Fatal(err)
	}
	if l.Path != dir || len(l.Entries) != 2 || !l.Entries[0].Dir || l.Entries[1].Name != "b.txt" || l.Entries[1].Size != 5 {
		t.Fatalf("%+v", l)
	}
	if _, err := filetransferapp.List(caller.request(), "nothing"); err == nil {
		t.Fatal("ないディレクトリでエラーにならない")
	}
}

// 制限は受ける側（相手から依頼が来る側）で効き、逆向きには効かない。
func TestPolicyInCall(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("sh を使う")
	}
	host, caller, err := pair(t)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	host.dir(dir)
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("A"), 0o644)
	err = host.allow("run,get", []string{"echo hi", "cat"})
	if err != nil {
		t.Fatal(err)
	}

	run := func(s *testCall, cmd string, stdin io.Reader) (int, string, error) {
		var out bytes.Buffer
		code, err := runOn(s, cmd, "", stdin, &out, io.Discard, nil)
		return code, out.String(), err
	}
	// 許したコマンドはシェルを通さずに動く（引用符の中の記号は文字として渡る）
	if code, out, err := run(caller, `echo hi 'a|b' "$x"`, nil); err == nil || code != 126 {
		t.Fatalf("\"$x\" が通る: %d %q %v", code, out, err)
	}
	if code, out, err := run(caller, `echo hi 'a|b;c'`, nil); err != nil || code != 0 || out != "hi a|b;c\n" {
		t.Fatalf("許したコマンドが動かない: %d %q %v", code, out, err)
	}
	// 標準入力も渡る
	if code, out, err := run(caller, "cat", strings.NewReader("in\n")); err != nil || code != 0 || out != "in\n" {
		t.Fatalf("cat: %d %q %v", code, out, err)
	}
	// 許していないコマンド・シェルの記号は断る
	for _, cmd := range []string{"echo bye", "rm a.txt", "echo hi; rm a.txt", "cat a.txt | sh"} {
		if code, _, err := run(caller, cmd, nil); err == nil || code != 126 || !strings.Contains(err.Error(), "許して") && !strings.Contains(err.Error(), "使えません") {
			t.Fatalf("%q を断らない: %d %v", cmd, code, err)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "a.txt")); err != nil {
		t.Fatal("消された")
	}

	// get は許し、send・forward・一覧は許さない（get を許すので一覧は見せる）
	back := t.TempDir()
	if _, err := getOn(caller, "a.txt", back, false, nil); err != nil {
		t.Fatalf("get が通らない: %v", err)
	}
	src := filepath.Join(back, "a.txt")
	if _, err := sendOn(caller, src, "b.txt", false, nil); err == nil || !strings.Contains(err.Error(), "send を許していません") {
		t.Fatalf("send を断らない: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "b.txt")); err == nil {
		t.Fatal("send で置かれた")
	}
	conn, other := net.Pipe()
	defer conn.Close()
	defer other.Close()
	if err := forwardOn(caller, conn, "127.0.0.1:1"); err == nil || !strings.Contains(err.Error(), "forward を許していません") {
		t.Fatalf("forward を断らない: %v", err)
	}
	if _, err := filetransferapp.List(caller.request(), ""); err != nil {
		t.Fatalf("get を許すのに一覧が見えない: %v", err)
	}

	// 逆向き（host から caller へ）は限らない
	if code, out, err := run(host, "echo a | tr a b", nil); err != nil || code != 0 || out != "b\n" {
		t.Fatalf("逆向きが限られている: %d %q %v", code, out, err)
	}

	// 何も許さない
	_ = host.allow("none", nil)
	if code, _, err := run(caller, "echo hi", nil); err == nil || code != 126 {
		t.Fatalf("none で run を断らない: %d %v", code, err)
	}
	if _, err := filetransferapp.List(caller.request(), ""); err == nil || !strings.Contains(err.Error(), "ls を許していません") {
		t.Fatalf("none で一覧が見える: %v", err)
	}
	// 一覧だけを許す
	_ = host.allow("ls", nil)
	if _, err := filetransferapp.List(caller.request(), ""); err != nil {
		t.Fatalf("ls を許すのに一覧が見えない: %v", err)
	}
	if _, err := getOn(caller, "a.txt", t.TempDir(), false, nil); err == nil || !strings.Contains(err.Error(), "get を許していません") {
		t.Fatalf("ls だけなのに get が通る: %v", err)
	}
	if !strings.Contains(host.call.Status(), "相手がこちらでできること: ls\n") {
		t.Fatalf("状態に出ない: %s", host.call.Status())
	}
	// 通話はまだ使える
	if _, out, err := run(host, "echo ok", nil); err != nil || out != okLine {
		t.Fatalf("その後の run が通らない: %q %v", out, err)
	}
}
