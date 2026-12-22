// Package infra は通話の通信路を、実際の接続（TCP・制御ソケット・パイプ）の上で動かす。
package infra

import (
	"io"
	"sync"

	"github.com/perorin0418/naisen/internal/transport/domain"
)

// Conn は枠を読み書きする接続。書き込みは複数のゴルーチンから同時に呼べる。
type Conn struct {
	c  io.ReadWriteCloser
	mu sync.Mutex
}

// NewConn は c を枠の接続として包む。
func NewConn(c io.ReadWriteCloser) *Conn { return &Conn{c: c} }

// Close は接続を閉じる。
func (c *Conn) Close() error { return c.c.Close() }

// Write は枠を1つ書く。
func (c *Conn) Write(f *domain.Frame) error {
	buf, err := domain.EncodeFrame(f)
	if err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	_, err = c.c.Write(buf)
	return err
}

// Read は枠を1つ読む。同時に呼べるのは1つのゴルーチンだけ。
func (c *Conn) Read() (*domain.Frame, error) { return domain.DecodeFrame(c.c) }

// NewRequest は、通話中のプロセスへの接続 c（制御ソケットか、対話プロンプトのパイプ）の上で始める流れを作る。
func NewRequest(c io.ReadWriteCloser) *domain.Stream {
	fc := NewConn(c)
	return domain.NewRequester(fc.Write, fc.Read)
}
