package session

import (
	"bytes"
	"crypto/sha256"
	"io"
	"net"
	"strings"
	"sync"
	"testing"
	"time"
)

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
	host, caller, err := pair(t, true)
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
		code, err := Run(client(caller), "head -c 52428800 /dev/zero", "", nil, slow, io.Discard, nil)
		slowDone <- res{code, err}
	}()
	time.Sleep(500 * time.Millisecond) // 遅い依頼の枠が尽きるまで

	for name, s := range map[string]*Session{"同じ向き": caller, "逆向き": host} {
		done := make(chan string, 1)
		go func() {
			var out bytes.Buffer
			_, _ = Run(client(s), "echo ok", "", nil, &out, io.Discard, nil)
			done <- out.String()
		}()
		select {
		case got := <-done:
			if got != "ok\n" {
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
	_, caller, err := pair(t, true)
	if err != nil {
		t.Fatal(err)
	}
	cancel := make(chan struct{}, 1)
	go func() { time.Sleep(500 * time.Millisecond); cancel <- struct{}{} }()
	start := time.Now()
	code, _ := Run(client(caller), "sleep 30", "", infiniteReader{}, io.Discard, io.Discard, cancel)
	if code != 130 || time.Since(start) > 5*time.Second {
		t.Fatalf("取り消せない: code=%d %s", code, time.Since(start))
	}
	// 通話はまだ使える
	var out bytes.Buffer
	if code, err := Run(client(caller), "echo ok", "", nil, &out, io.Discard, nil); err != nil || code != 0 || out.String() != "ok\n" {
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
	host, caller, err := pair(t, true)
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
			go func() { fdone <- Forward(client(s), fwd, target) }()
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
	_, caller, err := pair(t, true)
	if err != nil {
		t.Fatal(err)
	}
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	addr := ln.Addr().String()
	ln.Close() // 誰も待っていないポート
	_, fwd := tcpPair(t)
	if err := Forward(client(caller), fwd, addr); err == nil || !strings.Contains(err.Error(), "つなげません") {
		t.Fatalf("つなげないことが伝わらない: %v", err)
	}
}

// 転送の利用者が読まなくても、ほかの依頼は止まらない。利用者が切れば、転送も終わる。
func TestForwardStalledReader(t *testing.T) {
	host, caller, err := pair(t, true)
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
	go func() { fdone <- Forward(client(caller), fwd, ln.Addr().String()) }()
	time.Sleep(500 * time.Millisecond)

	for name, s := range map[string]*Session{"同じ向き": caller, "逆向き": host} {
		done := make(chan string, 1)
		go func() {
			var out bytes.Buffer
			_, _ = Run(client(s), "echo ok", "", nil, &out, io.Discard, nil)
			done <- out.String()
		}()
		select {
		case got := <-done:
			if got != "ok\n" {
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
