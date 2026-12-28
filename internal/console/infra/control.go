package infra

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/user"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/perorin0418/naisen/internal/console/app"
	line "github.com/perorin0418/naisen/internal/line/domain"
	transport "github.com/perorin0418/naisen/internal/transport/domain"
	transportinfra "github.com/perorin0418/naisen/internal/transport/infra"
)

// 制御ソケットだけで使う依頼の種類の名前。
const (
	opStatus = "status" // 電話の状態（結果は msg に JSON）
	opHangup = "hangup" // 電話を切る
)

// sockDir は制御ソケットを置くディレクトリを返す。電話ごとに <番号>.sock を作り、単発コマンドや gui がつなぐ。
// 環境変数 NAISEN_SOCK_DIR で変えられる。
func sockDir() string {
	if d := os.Getenv("NAISEN_SOCK_DIR"); d != "" {
		return d
	}
	dir := os.TempDir()
	if runtime.GOOS != "windows" {
		if d := os.Getenv("XDG_RUNTIME_DIR"); d != "" {
			dir = d
		}
	}
	name := "user"
	if u, err := user.Current(); err == nil {
		name = u.Username
	}
	name = regexp.MustCompile(`[^A-Za-z0-9._-]`).ReplaceAllString(name, "_")
	return filepath.Join(dir, "naisen-"+name)
}

func sockPath(n int) string { return filepath.Join(sockDir(), strconv.Itoa(n)+".sock") }

func alive(p string) bool {
	c, err := net.DialTimeout("unix", p, 500*time.Millisecond)
	if err != nil {
		return false
	}
	c.Close()
	return true
}

// claimLine は番号 n の制御ソケットで待ち受ける。ほかの電話が使っていればエラーにする。
func claimLine(n int) (net.Listener, error) {
	dir := sockDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	p := sockPath(n)
	if alive(p) {
		return nil, fmt.Errorf("番号 %d はこのマシンのほかの naisen が使っています", n)
	}
	_ = os.Remove(p) // 前回の残り
	l, err := net.Listen("unix", p)
	if err != nil {
		return nil, err
	}
	_ = os.Chmod(p, 0o600)
	return l, nil
}

// releaseLine は番号 n の制御ソケットを片付ける。
func releaseLine(n int, l net.Listener) {
	l.Close()
	_ = os.Remove(sockPath(n))
}

// numbers はこのマシン（このユーザー）で動いている電話の番号を返す。
func numbers() []int {
	ents, err := os.ReadDir(sockDir())
	if err != nil {
		return nil
	}
	var ns []int
	for _, e := range ents {
		s, ok := strings.CutSuffix(e.Name(), ".sock")
		if !ok {
			continue
		}
		n, err := strconv.Atoi(s)
		if err != nil || !line.Number(n).Valid() {
			continue
		}
		if alive(sockPath(n)) {
			ns = append(ns, n)
		}
	}
	sort.Ints(ns)
	return ns
}

// Dial は番号 n の電話につなぐ。
func Dial(n int) (net.Conn, error) {
	c, err := net.DialTimeout("unix", sockPath(n), 3*time.Second)
	if err != nil {
		return nil, fmt.Errorf("このマシンに番号 %d の naisen はありません", n)
	}
	return c, nil
}

// Lines は、このマシン（このユーザー）で動いている電話。
type Lines struct{}

// Exists は番号 n の電話があるかを確かめる。
func (Lines) Exists(n int) error {
	c, err := Dial(n)
	if err != nil {
		return err
	}
	return c.Close()
}

// Infos は電話の状態を集める。
func (Lines) Infos() []app.LineInfo {
	var infos []app.LineInfo
	for _, n := range numbers() {
		c, err := Dial(n)
		if err != nil {
			continue
		}
		info, err := status(c)
		c.Close()
		if err != nil {
			continue
		}
		infos = append(infos, *info)
	}
	return infos
}

func status(c net.Conn) (*app.LineInfo, error) {
	msg, err := simple(c, opStatus)
	if err != nil {
		return nil, err
	}
	var info app.LineInfo
	if err := json.Unmarshal([]byte(msg), &info); err != nil {
		return nil, err
	}
	return &info, nil
}

// Hangup は、接続 c の電話を切る。
func Hangup(c net.Conn) error {
	_, err := simple(c, opHangup)
	return err
}

// simple は結果だけを返す依頼（status・hangup）を出す。
func simple(c net.Conn, op string) (string, error) {
	st := transportinfra.NewRequest(c)
	if err := st.Open(op, "", "", "", false); err != nil {
		return "", err
	}
	for {
		f, err := st.Next()
		if err != nil {
			return "", err
		}
		if f.Type == transport.KindResult {
			if f.Err != "" {
				return "", errors.New(f.Err)
			}
			return f.Msg, nil
		}
	}
}

// OnCall は、電話の今の通話。
type OnCall interface {
	Done() <-chan struct{}
	Hangup()
	Peer() string
	Status() string
}

// Phone は1つの電話（naisen か naisen call の1プロセス）。番号を制御ソケットで確保し、
// 単発コマンドや gui からの依頼を受け、通話中ならその通話に渡す。
type Phone struct {
	Waiting bool // 着信を待つ電話か

	number int
	mu     sync.Mutex
	call   OnCall
	mux    *transportinfra.Mux
}

// Reserve は番号 n の制御ソケットで待ち受け、依頼を受け始める。
func (p *Phone) Reserve(n line.Number) (release func(), err error) {
	l, err := claimLine(int(n))
	if err != nil {
		return nil, err
	}
	p.number = int(n)
	go p.serve(l)
	return func() { releaseLine(int(n), l) }, nil
}

// Number は確保した番号。
func (p *Phone) Number() int { return p.number }

// SetCall は今の通話を設定する（nil で通話なし）。
func (p *Phone) SetCall(call OnCall, mux *transportinfra.Mux) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.call, p.mux = call, mux
}

func (p *Phone) current() (OnCall, *transportinfra.Mux) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.call, p.mux
}

func (p *Phone) info() app.LineInfo {
	info := app.LineInfo{Number: p.number, Waiting: p.Waiting}
	if call, _ := p.current(); call != nil {
		select {
		case <-call.Done():
		default:
			info.InCall = true
			info.Peer = call.Peer()
			info.Status = call.Status()
		}
	}
	return info
}

// serve は制御ソケット l に来た接続を受け付ける。l が閉じられると戻る。
func (p *Phone) serve(l net.Listener) {
	for {
		c, err := l.Accept()
		if err != nil {
			return
		}
		go p.serveConn(c)
	}
}

func (p *Phone) serveConn(c net.Conn) {
	r, err := transportinfra.ReadRequest(c)
	if err != nil {
		return
	}
	if r.Op() == opStatus {
		b, _ := json.Marshal(p.info())
		r.Reply(string(b), "")
		return
	}
	call, mux := p.current()
	switch {
	case call == nil:
		r.Reply("", app.ErrNoCall.Error())
	case r.Op() == opHangup:
		call.Hangup()
		r.Reply("", "")
	default:
		mux.Relay(r)
	}
}

// Request は、今の通話で新しい流れを始める（対話プロンプト用。制御ソケットを通らない）。
func (p *Phone) Request() (*transport.Stream, io.Closer) {
	_, mux := p.current()
	a, b := net.Pipe()
	go func() {
		if r, err := transportinfra.ReadRequest(b); err == nil {
			mux.Relay(r)
		}
	}()
	return transportinfra.NewRequest(a), a
}
