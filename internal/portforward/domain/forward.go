// Package domain は、TCP の転送の決まり（指定の書き方・中継の終わり方）を定める。
package domain

import (
	"fmt"
	"strconv"
)

// ForwardSpec は転送の指定。
type ForwardSpec struct {
	Bind   string // 頼む側で待ち受けるアドレス（空ならすべてのアドレス）
	Port   int    // 頼む側で待ち受けるポート（0 なら空いているポート）
	Target string // 受ける側から見た宛先（ホスト:ポート。名前は受ける側で解決する）
}

// ParsePort はポートの数字を読む。
func ParsePort(s string) (int, error) {
	p, err := strconv.Atoi(s)
	if err != nil || p < 0 || p > 65535 {
		return 0, fmt.Errorf("ポートが正しくありません: %s", s)
	}
	return p, nil
}

// TargetPort は宛先のポートを確かめる（0 は使えない）。
func TargetPort(s string) error {
	if p, err := ParsePort(s); err != nil || p == 0 {
		return fmt.Errorf("ポートが正しくありません: %s", s)
	}
	return nil
}

// DefaultBind は、頼む側で待ち受けるアドレスの既定。
const DefaultBind = "127.0.0.1"

// DefaultHost は、宛先のホストを省いたときの、受ける側から見たホスト。
const DefaultHost = "localhost"

// Relay は、受ける側の、転送する接続1つの中継。両方の向きが終わったら中継を終える。
type Relay struct {
	state     relayState
	readDone  bool // 宛先から読む向きが終わった
	writeDone bool // 宛先へ書く向きが終わった
}

type relayState int

const (
	connecting relayState = iota
	relaying
	refused
	closed
)

// Refuse は、permission が断ったことを記録する。
func (r *Relay) Refuse() { r.state = refused }

// FailToConnect は、宛先につなげなかったことを記録する。
func (r *Relay) FailToConnect() { r.state = closed }

// Connected は、宛先につながったことを記録する。
func (r *Relay) Connected() { r.state = relaying }

// ReadEnded は、宛先が送り終えたことを記録する。
func (r *Relay) ReadEnded() { r.readDone = true; r.finishIfDone() }

// WriteEnded は、頼んだ側が送り終えたことを記録する。
func (r *Relay) WriteEnded() { r.writeDone = true; r.finishIfDone() }

func (r *Relay) finishIfDone() {
	if r.readDone && r.writeDone {
		r.state = closed
	}
}

// Abort は、取り消しか、途中で読み書きできなくなって中継をやめたことを記録する。
func (r *Relay) Abort() { r.state = closed }

// Relaying は、まだ中継しているかを返す。
func (r *Relay) Relaying() bool { return r.state == relaying }

// Writable は、宛先へ書く向きがまだ続いているかを返す。
func (r *Relay) Writable() bool { return !r.writeDone }
