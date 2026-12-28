// Package infra は、内線どうしの取り交わしと電話帳の問い合わせを、実際のネットワークで行う。
package infra

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"time"

	"github.com/perorin0418/naisen/internal/line/app"
	"github.com/perorin0418/naisen/internal/line/domain"
)

// Network は実際のネットワーク。
type Network struct{}

// Address は番号 n の内線のアドレス（host:port）。
func (Network) Address(host string, n domain.Number) string {
	return net.JoinHostPort(host, strconv.Itoa(n.Port()))
}

// Call は発信し、受諾されるまで待つ。ctx が終わると発信をやめる。
func (w Network) Call(ctx context.Context, host string, n domain.Number, local domain.CallInfo, ringing func()) (io.ReadWriteCloser, *domain.CallInfo, error) {
	conn, info, err := call(ctx, w.Address(host, n), local, ringing)
	if err != nil {
		var oe *net.OpError
		var de *net.DNSError
		if (errors.As(err, &oe) && oe.Op == "dial") || errors.As(err, &de) {
			err = app.Unreachable{Err: err}
		}
		return nil, nil, err
	}
	return conn, info, nil
}

func call(ctx context.Context, addr string, local domain.CallInfo, ringing func()) (net.Conn, *domain.CallInfo, error) {
	d := net.Dialer{Timeout: domain.DialTimeout, KeepAlive: 15 * time.Second}
	c, err := d.DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, nil, err
	}
	stop := context.AfterFunc(ctx, func() { c.Close() })
	defer stop()
	if err := (&domain.HandshakeFrame{Type: domain.KindHello, Hello: &local}).Send(c); err != nil {
		c.Close()
		return nil, nil, err
	}
	if ringing != nil {
		ringing()
	}
	_ = c.SetReadDeadline(time.Now().Add(domain.ReplyTimeout))
	f, err := domain.ReadHandshake(c)
	_ = c.SetReadDeadline(time.Time{})
	if err != nil {
		c.Close()
		if ctx.Err() != nil {
			return nil, nil, ctx.Err()
		}
		return nil, nil, fmt.Errorf("相手の返事を受け取れません: %w", err)
	}
	info, err := domain.Handshake{Reply: f}.Result()
	if err != nil {
		c.Close()
		return nil, nil, err
	}
	return c, info, nil
}

// Lookup はホスト名の先頭の IP アドレスを返す。
func (Network) Lookup(ctx context.Context, host string) (string, bool) {
	ips, err := net.DefaultResolver.LookupHost(ctx, host)
	if err != nil || len(ips) == 0 {
		return "", false
	}
	return ips[0], true
}

// Probe は内線に問い合わせて、その情報を返す（着信にはならない）。
func (w Network) Probe(ctx context.Context, host string, n domain.Number) (*domain.CallInfo, error) {
	return probe(ctx, w.Address(host, n))
}

func probe(ctx context.Context, addr string) (*domain.CallInfo, error) {
	d := net.Dialer{Timeout: time.Second}
	c, err := d.DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, err
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(2 * time.Second))
	if err := (&domain.HandshakeFrame{Type: domain.KindHello, Hello: &domain.CallInfo{Version: domain.Version, Probe: true}}).Send(c); err != nil {
		return nil, err
	}
	f, err := domain.ReadHandshake(c)
	if err != nil {
		return nil, err
	}
	if f.Type != domain.KindInfo || f.Hello == nil {
		return nil, errors.New("naisen ではありません")
	}
	return f.Hello, nil
}

// Listen は番号 n のポートで、着信を待ち受ける。
func (w Network) Listen(bind string, n domain.Number) (app.Door, error) {
	ln, err := net.Listen("tcp", w.Address(bind, n))
	if err != nil {
		return nil, err
	}
	return &door{ln: ln}, nil
}

type door struct {
	ln net.Listener
	pc net.PacketConn // 問い合わせを待つ UDP（取れなければ nil）
}

func (d *door) Accept() (app.Knock, error) {
	c, err := d.ln.Accept()
	if err != nil {
		return nil, err
	}
	return knock{c}, nil
}

// AnswerProbes は、TCP と同じアドレス・ポートの UDP で、問い合わせに答え始める。
func (d *door) AnswerProbes(info func() domain.CallInfo) {
	pc, err := net.ListenPacket("udp", d.ln.Addr().String())
	if err != nil {
		return
	}
	d.pc = pc
	go serveDiscovery(pc, info)
}

func (d *door) Close() {
	if d.pc != nil {
		d.pc.Close()
	}
	d.ln.Close()
}

type knock struct{ c net.Conn }

// Read は最初の枠（発信か問い合わせ）を読む。
func (k knock) Read() (app.Incoming, error) {
	c := k.c
	_ = c.SetReadDeadline(time.Now().Add(domain.HelloTimeout))
	f, err := domain.ReadHandshake(c)
	_ = c.SetReadDeadline(time.Time{})
	if err != nil || f.Type != domain.KindHello || f.Hello == nil {
		c.Close()
		return nil, fmt.Errorf("%s からの接続は naisen の発信ではありませんでした", c.RemoteAddr())
	}
	return &incoming{c: c, info: f.Hello}, nil
}

type incoming struct {
	c    net.Conn
	info *domain.CallInfo
}

func (i *incoming) Info() *domain.CallInfo { return i.info }
func (i *incoming) Close()                 { i.c.Close() }

func (i *incoming) ReplyInfo(local domain.CallInfo) {
	defer i.c.Close()
	_ = i.c.SetWriteDeadline(time.Now().Add(domain.BusyTimeout))
	_ = (&domain.HandshakeFrame{Type: domain.KindInfo, Hello: &local}).Send(i.c)
}

func (i *incoming) RejectBusy() {
	_ = i.c.SetWriteDeadline(time.Now().Add(domain.BusyTimeout))
	i.Reject(domain.BusyReason)
}

func (i *incoming) Reject(why string) {
	defer i.c.Close()
	_ = (&domain.HandshakeFrame{Type: domain.KindReject, Msg: why}).Send(i.c)
}

// Watch は、返事を待つ間に発信側が切ったら気づけるように、読み込みを待っておく。
// 発信側は返事が来るまで何も送らないので、読めたら（またはエラーなら）切られたとみなす。
func (i *incoming) Watch() (<-chan struct{}, func() bool) {
	c := i.c
	gone := make(chan struct{})
	readDone := make(chan struct{})
	go func() {
		var b [1]byte
		_, err := c.Read(b[:])
		var ne net.Error
		if !(errors.As(err, &ne) && ne.Timeout()) {
			close(gone)
		}
		close(readDone)
	}()
	return gone, func() bool {
		_ = c.SetReadDeadline(time.Now()) // 待っている読み込みを止める
		<-readDone
		_ = c.SetReadDeadline(time.Time{})
		select {
		case <-gone:
			return true
		default:
			return false
		}
	}
}

func (i *incoming) Welcome(local domain.CallInfo) (io.ReadWriteCloser, error) {
	if err := (&domain.HandshakeFrame{Type: domain.KindWelcome, Hello: &local}).Send(i.c); err != nil {
		i.c.Close()
		return nil, err
	}
	return i.c, nil
}
