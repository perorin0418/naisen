// Package infra は、TCP の転送のための接続と待ち受け。
package infra

import (
	"io"
	"net"
	"strconv"
	"time"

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
func Listen(spec domain.ForwardSpec) (net.Listener, error) {
	return net.Listen("tcp", net.JoinHostPort(spec.Bind, strconv.Itoa(spec.Port)))
}
