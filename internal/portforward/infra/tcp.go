// Package infra は、TCP の転送のための接続と待ち受け。
package infra

import (
	"io"
	"net"
	"strconv"
	"time"

	"github.com/perorin0418/naisen/internal/portforward/app"
	"github.com/perorin0418/naisen/internal/portforward/domain"
)

// ParseTarget は PORT か HOST:PORT を host:port にする（HOST を省くと、受ける側の localhost）。
func ParseTarget(s string) (string, error) {
	if _, err := strconv.Atoi(s); err == nil {
		s = domain.DefaultHost + ":" + s
	}
	host, port, err := net.SplitHostPort(s)
	if err != nil {
		return "", err
	}
	if err := domain.TargetPort(port); err != nil {
		return "", err
	}
	if host == "" {
		host = domain.DefaultHost
	}
	return net.JoinHostPort(host, port), nil
}

// Dial は宛先 target（host:port）に、10 秒の期限で TCP でつなぐ。
func Dial(target string) (io.ReadWriteCloser, error) {
	c, err := net.DialTimeout("tcp", target, 10*time.Second)
	if err != nil {
		return nil, err
	}
	return c, nil
}

// Listen は、頼む側の待ち受けを始める。
func Listen(spec domain.ForwardSpec) (*Door, error) {
	ln, err := net.Listen("tcp", net.JoinHostPort(spec.Bind, strconv.Itoa(spec.Port)))
	if err != nil {
		return nil, err
	}
	return &Door{ln.(*net.TCPListener)}, nil
}

// Door は、頼む側の待ち受けのポート。
type Door struct{ ln *net.TCPListener }

type accepted struct{ *net.TCPConn }

func (c accepted) From() string { return c.RemoteAddr().String() }

// Accept は接続を1つ受け付ける。
func (d *Door) Accept() (app.Conn, error) {
	c, err := d.ln.AcceptTCP()
	if err != nil {
		return nil, err
	}
	return accepted{c}, nil
}

// Addr は待ち受けているアドレス。
func (d *Door) Addr() string { return d.ln.Addr().String() }

// Close は待ち受けをやめる。
func (d *Door) Close() { d.ln.Close() }
