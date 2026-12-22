package domain

import (
	"sync"
	"time"
)

// Call は1つの通話。終わった理由は、最初についたものだけを残す。
type Call struct {
	Started time.Time

	mu     sync.Mutex
	reason string
}

func (c *Call) end(reason string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.reason == "" {
		c.reason = reason
	}
}

// HungUp は、こちらから切ったことを記録する。
func (c *Call) HungUp() { c.end("電話を切りました") }

// PeerHungUp は、相手が切ったことを記録する。
func (c *Call) PeerHungUp() { c.end("相手が電話を切りました") }

// Lost は、接続が読めなくなったことを記録する。
func (c *Call) Lost() { c.end("通話が切れました") }

// Reason は通話が終わった理由。
func (c *Call) Reason() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.reason
}

// OutgoingCall は1回の発信。
type OutgoingCall struct {
	Number Number   // かける番号（0 なら、電話帳で探す）
	Hosts  []string // かける先のホストの候補（この順に試す）

	state outgoingState
}

type outgoingState int

const (
	dialing outgoingState = iota
	outgoingInCall
	outgoingClosed
)

// NewOutgoingCall は、引数のホスト host、環境変数 NAISEN_HOST の値 env、コンテナの中かから、かける先の候補を決める。
func NewOutgoingCall(n Number, host, env string, inContainer bool) *OutgoingCall {
	return &OutgoingCall{Number: n, Hosts: HostCandidates(host, env, inContainer)}
}

// HostCandidates はかける先のホストの候補を返す。
// コンテナの中ならホスト（host.containers.internal・host.docker.internal）とこのコンテナ自身、
// ホストなら 127.0.0.1（このマシンの内線と、ポートを公開したコンテナの内線）。
func HostCandidates(host, env string, inContainer bool) []string {
	switch {
	case host != "":
		return []string{host}
	case env != "":
		return []string{env}
	case inContainer:
		return []string{"host.containers.internal", "host.docker.internal", "127.0.0.1"}
	}
	return []string{"127.0.0.1"}
}

// Pick は番号を省いた発信で、電話帳 d から、空いていて版が同じ内線がちょうど1つのときに、それをかける先にする。
// 決められなければ false と、かけられる内線（無ければ空）を返す。
func (o *OutgoingCall) Pick(d *Directory) (free []*CallInfo, ok bool) {
	for _, x := range d.Entries {
		if !x.Busy && x.Version == Version {
			free = append(free, x)
		}
	}
	if len(free) != 1 {
		return free, false
	}
	o.Number, o.Hosts = free[0].Number, []string{free[0].Addr}
	return free, true
}

// Connected は、相手が受けたことを記録する。
func (o *OutgoingCall) Connected() {
	if o.state == dialing {
		o.state = outgoingInCall
	}
}

// Close は、発信か通話が終わったことを記録する。
func (o *OutgoingCall) Close() { o.state = outgoingClosed }
