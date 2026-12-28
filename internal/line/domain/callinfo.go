package domain

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"math/big"

	permission "github.com/perorin0418/naisen/internal/permission/domain"
	transport "github.com/perorin0418/naisen/internal/transport/domain"
)

// ProtocolVersion は通信の版。発信側と着信側で違えば通話しない。
type ProtocolVersion int

// Version は、この naisen の通信の版。
// 3: 流れごとの流量と TCP の転送を足した。
const Version ProtocolVersion = 3

// CheckCaller は、発信側の版 caller が、この側の版と同じかを確かめる。
func (v ProtocolVersion) CheckCaller(caller ProtocolVersion) error {
	if caller == v {
		return nil
	}
	return fmt.Errorf("naisen の通信の版が違います（相手 %d、発信側 %d）。同じ版の naisen を使ってください", v, caller)
}

// ConfirmCode は確認コード（4 桁の数字）。発信側が作り、両方の画面に出す。
type ConfirmCode string

// NewConfirmCode は、暗号の乱数 random から確認コードを作る。乱数が取れなければ 0000 にする。
func NewConfirmCode(random io.Reader) ConfirmCode {
	n, err := rand.Int(random, big.NewInt(10000))
	if err != nil {
		return "0000"
	}
	return ConfirmCode(fmt.Sprintf("%04d", n.Int64()))
}

// CallInfo は発信側・着信側の情報。
type CallInfo struct {
	Version ProtocolVersion   `json:"version"`
	Number  Number            `json:"number,omitempty"` // 電話の番号
	Probe   bool              `json:"probe,omitempty"`  // 問い合わせだけ（電話帳）。着信にしない
	Busy    bool              `json:"busy,omitempty"`   // 問い合わせの答え: 通話中（または呼び出し中）
	Auto    bool              `json:"auto,omitempty"`   // 問い合わせの答え: 自動で取る内線
	Addr    string            `json:"addr,omitempty"`   // 電話帳の表示用: 見つけたアドレス（通信では使わない）
	Host    string            `json:"host"`
	User    string            `json:"user"`
	Cwd     string            `json:"cwd"`
	Profile string            `json:"profile,omitempty"` // koya のプロファイル（KOYA_PROFILE）
	Code    ConfirmCode       `json:"code,omitempty"`    // 確認コード
	OS      string            `json:"os"`
	Limits  *permission.Grant `json:"limits,omitempty"` // 相手に許すこと（nil なら何でも許す。表示用で、確かめるのは許す側）
}

// 最初の取り交わしの枠の種類。
const (
	KindHello   = "hello"   // 発信側 → 着信側: 発信の情報（Probe なら問い合わせだけ）
	KindInfo    = "info"    // 着信側 → 問い合わせ側: 自分の情報
	KindWelcome = "welcome" // 着信側 → 発信側: 受諾
	KindReject  = "reject"  // 着信側 → 発信側: 拒否・話し中など（Msg に理由）
)

// HandshakeFrame は最初の取り交わしの枠。通信の版によらず、形を変えない。
type HandshakeFrame struct {
	Type  string    `json:"t"`
	Msg   string    `json:"msg,omitempty"`
	Hello *CallInfo `json:"hello,omitempty"`
}

// Send は枠を w に書く。
func (f *HandshakeFrame) Send(w io.Writer) error {
	b, err := transport.Encode(f, nil)
	if err != nil {
		return err
	}
	_, err = w.Write(b)
	return err
}

// receivedHandshake は、受け取った枠のヘッダーの形。取り交わしで使わない項目も、型が違えば読めない枠として扱う。
type receivedHandshake struct {
	HandshakeFrame
	ID    uint32 `json:"id"`
	Op    string `json:"op"`
	Cmd   string `json:"cmd"`
	Dir   string `json:"dir"`
	Path  string `json:"path"`
	Force bool   `json:"force"`
	Code  int    `json:"code"`
	Err   string `json:"err"`
	Win   int    `json:"win"`
}

// ReadHandshake は r から枠を1つ読む。
func ReadHandshake(r io.Reader) (*HandshakeFrame, error) {
	f := &receivedHandshake{}
	if _, err := transport.Decode(r, f); err != nil {
		return nil, err
	}
	return &f.HandshakeFrame, nil
}

// Handshake は、発信した側が受け取った応答を読み解く。
type Handshake struct{ Reply *HandshakeFrame }

// Result は、受けられたら相手の情報を、そうでなければ理由を返す。
func (h Handshake) Result() (*CallInfo, error) {
	switch {
	case h.Reply.Type == KindWelcome && h.Reply.Hello != nil:
		return h.Reply.Hello, nil
	case h.Reply.Type == KindReject:
		return nil, errors.New(h.Reply.Msg)
	}
	return nil, errors.New("相手が naisen ではないようです")
}
