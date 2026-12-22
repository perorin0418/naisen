package infra

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"time"

	filetransfer "github.com/perorin0418/naisen/internal/filetransfer/app"
	line "github.com/perorin0418/naisen/internal/line/app"
	transport "github.com/perorin0418/naisen/internal/transport/domain"
	transportinfra "github.com/perorin0418/naisen/internal/transport/infra"
)

// Gui は naisen gui。127.0.0.1 でページを出し、ウィンドウからの依頼を電話に渡す。
type Gui struct {
	Line     int           // 使う電話の番号
	LocalDir string        // 左（こちら側）に最初に出すディレクトリ（絶対パス）
	Self     func() string // この側の user@host（左のペーンの見出し用。表示のたびに調べる）
	Page     []byte
	Disk     filetransfer.GuiDisk
	NoOpen   bool
	Screen   *line.Screen

	files filetransfer.Gui
	token string
	host  string // 受け付ける Host ヘッダー

	mu       sync.Mutex
	lastSeen time.Time
	closed   bool
}

// Run はウィンドウを開き、閉じられるか Ctrl-C まで続ける。
func (g *Gui) Run() error {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	tok := make([]byte, 16)
	_, _ = rand.Read(tok)
	g.token, g.host, g.lastSeen = hex.EncodeToString(tok), ln.Addr().String(), time.Now()
	g.files = filetransfer.Gui{Disk: g.Disk, LocalDir: g.LocalDir, Connect: g.connect}
	u := fmt.Sprintf("http://%s/?t=%s", g.host, g.token)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", g.page)
	mux.HandleFunc("GET /api/status", g.api(g.status))
	mux.HandleFunc("GET /api/ls", g.api(g.list))
	mux.HandleFunc("GET /api/lls", g.api(g.localList))
	mux.HandleFunc("POST /api/put", g.api(g.put))
	mux.HandleFunc("POST /api/upload", g.api(g.upload))
	mux.HandleFunc("POST /api/get", g.api(g.get))
	mux.HandleFunc("GET /api/download/{name}", g.download)
	mux.HandleFunc("POST /api/bye", g.api(g.bye))
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = srv.Serve(ln) }()

	g.Screen.Log("番号 %d のウィンドウを開きます: %s", g.Line, u)
	if g.NoOpen || !openWindow(u) {
		g.Screen.Log("ブラウザーで上の URL を開いてください（終わるには Ctrl-C）")
	}

	in := NewInput(false) // Ctrl-C は、ウィンドウを開いてから受け取る
	tick := time.NewTicker(2 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-in.Interrupt:
			fmt.Fprintln(g.Screen.Out)
			return nil
		case <-tick.C:
			g.mu.Lock()
			idle := time.Since(g.lastSeen)
			closed := g.closed
			g.mu.Unlock()
			// ウィンドウが閉じられた（bye が届いて、その後に開き直されていない）ときだけ終わる。
			// 音沙汰がないだけでは終わらない。最小化や裏に回したウィンドウは、ブラウザーがページを止めて
			// 状態の問い合わせが長く届かなくなることがあり、そこで終わると、戻ったときにやり取りできなくなるため。
			if closed && idle > 5*time.Second {
				g.Screen.Log("ウィンドウが閉じられたので終わります")
				return nil
			}
		}
	}
}

func (g *Gui) connect() (*transport.Stream, io.Closer, error) { return Open(g.Line) }

// Open は、番号 n の電話につないで新しい流れを始める。使い終わったら閉じる。
func Open(n int) (*transport.Stream, io.Closer, error) {
	c, err := Dial(n)
	if err != nil {
		return nil, nil, err
	}
	return transportinfra.NewRequest(c), c, nil
}

func (g *Gui) touch(closed bool) {
	g.mu.Lock()
	g.lastSeen = time.Now()
	g.closed = closed
	g.mu.Unlock()
}

func (g *Gui) page(w http.ResponseWriter, r *http.Request) {
	if !g.sameHost(r) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	_, _ = w.Write(g.Page)
}

// sameHost は Host ヘッダーが自分のアドレスかを確かめる（DNS の付け替えでほかのサイトから呼ばれないように）。
func (g *Gui) sameHost(r *http.Request) bool { return r.Host == g.host }

func (g *Gui) allowed(r *http.Request, token string) bool {
	return g.sameHost(r) && subtle.ConstantTimeCompare([]byte(token), []byte(g.token)) == 1
}

// api はトークン（URL に含まれる文字列）を確かめてから h を呼ぶ。結果は JSON で返す。
func (g *Gui) api(h func(r *http.Request) (any, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		t := r.Header.Get("X-Naisen-Token")
		if t == "" {
			t = r.URL.Query().Get("t")
		}
		if !g.allowed(r, t) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		g.touch(false)
		v, err := h(r)
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		if err != nil {
			w.WriteHeader(http.StatusBadGateway)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		}
		_ = json.NewEncoder(w).Encode(v)
	}
}

func (g *Gui) status(r *http.Request) (any, error) {
	res := map[string]any{"local": g.LocalDir, "line": g.Line, "inCall": false, "self": g.Self()}
	c, err := Dial(g.Line)
	if err != nil {
		res["message"] = fmt.Sprintf("番号 %d の naisen が終わっています", g.Line)
		return res, nil
	}
	defer c.Close()
	info, err := status(c)
	if err != nil {
		return nil, err
	}
	res["inCall"] = info.InCall
	res["peer"] = info.Peer
	if info.InCall {
		res["message"] = info.Status
	} else {
		res["message"] = fmt.Sprintf("番号 %d: 通話していません。通話が始まると、ここに相手側のファイルが出ます", g.Line)
	}
	return res, nil
}

func (g *Gui) list(r *http.Request) (any, error) {
	return g.files.RemoteList(r.URL.Query().Get("path"))
}

func (g *Gui) localList(r *http.Request) (any, error) {
	return g.files.LocalList(r.URL.Query().Get("path"))
}

func (g *Gui) put(r *http.Request) (any, error) {
	q := r.URL.Query()
	return g.files.Put(q.Get("path"), q.Get("dir"), q.Get("force") == "1")
}

func (g *Gui) get(r *http.Request) (any, error) {
	q := r.URL.Query()
	return g.files.Get(q.Get("path"), q.Get("dir"), q.Get("force") == "1")
}

// upload はドロップされたファイルを、相手側の dir に送る。
// フォームの各ファイルの名前は "f:" + encodeURIComponent(ドロップした位置からの相対パス)。
func (g *Gui) upload(r *http.Request) (any, error) {
	q := r.URL.Query()
	var mr *multipart.Reader
	return g.files.Drop(func() (*filetransfer.Dropped, error) {
		if mr == nil {
			var err error
			if mr, err = r.MultipartReader(); err != nil {
				return nil, err
			}
		}
		return nextDropped(mr)
	}, q.Get("dir"), q.Get("force") == "1")
}

func nextDropped(mr *multipart.Reader) (*filetransfer.Dropped, error) {
	for {
		part, err := mr.NextPart()
		if err != nil {
			return nil, err
		}
		name, ok := strings.CutPrefix(part.FormName(), "f:")
		if !ok {
			part.Close()
			continue
		}
		rel, err := url.PathUnescape(name)
		if err != nil {
			return nil, err
		}
		return &filetransfer.Dropped{Label: name, Path: rel, Content: part}, nil
	}
}

func (g *Gui) bye(r *http.Request) (any, error) {
	g.touch(true)
	return map[string]bool{"ok": true}, nil
}

// download は相手側の path を受け取って、ブラウザーにそのまま渡す（ウィンドウの外へのドラッグで使う）。
// フォルダーは zip にする。ドラッグ先からは URL だけで取りに来るので、トークンは URL の t で受け取る。
func (g *Gui) download(w http.ResponseWriter, r *http.Request) {
	if !g.allowed(r, r.URL.Query().Get("t")) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	g.touch(false)
	f, err := g.files.Fetch(r.URL.Query().Get("path"))
	if err != nil {
		code := http.StatusBadGateway
		var le filetransfer.LocalError
		if errors.As(err, &le) {
			code = http.StatusInternalServerError
		}
		http.Error(w, err.Error(), code)
		return
	}
	defer f.Close()
	name := filepath.Base(f.Path)
	if !f.IsDir {
		w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
		http.ServeFile(w, r, f.Path)
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name + ".zip"}))
	f.Zip(w)
}
