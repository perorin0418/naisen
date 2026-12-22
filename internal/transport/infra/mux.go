package infra

import (
	"errors"
	"io"
	"sync"

	"github.com/perorin0418/naisen/internal/transport/domain"
)

// Ending は通話の終わり方を受け取り、終わった理由の文を返す口（内線が中身を入れる）。
type Ending interface {
	HungUp()        // こちらから切った
	PeerHungUp()    // 相手が切った
	Lost()          // 接続が読めなくなった
	Reason() string // 最初についた理由
}

// Handler は、相手が始めた流れを1つ処理し、結果を返す。
type Handler func(*domain.Stream)

// Mux は1本の接続の上に、いくつもの流れを同時に流す。
type Mux struct {
	peer     *Conn
	caller   bool
	ending   Ending
	handlers map[string]Handler

	mu     sync.Mutex
	nextID domain.StreamID
	ours   map[domain.StreamID]*domain.StreamFlow // この側が始めた流れ
	theirs map[domain.StreamID]*domain.StreamFlow // 相手が始めた流れ
	closed bool
	done   chan struct{}
}

// NewMux は、通話が始まった接続 c の通信路を作る。caller は発信した内線の側かどうか。
// handlers は依頼の種類ごとの処理先。Run を呼ぶと動き出す。
func NewMux(c io.ReadWriteCloser, caller bool, ending Ending, handlers map[string]Handler) *Mux {
	return &Mux{
		peer: NewConn(c), caller: caller, ending: ending, handlers: handlers,
		nextID: domain.FirstStreamID(caller),
		ours:   map[domain.StreamID]*domain.StreamFlow{}, theirs: map[domain.StreamID]*domain.StreamFlow{},
		done: make(chan struct{}),
	}
}

// Done は接続が終わると閉じる。
func (m *Mux) Done() <-chan struct{} { return m.done }

// Hangup は電話を切る。相手に bye を送ってから接続を閉じる。
func (m *Mux) Hangup() {
	m.ending.HungUp()
	_ = m.peer.Write(&domain.Frame{Type: domain.KindBye})
	_ = m.peer.Close()
}

// Run は相手からの枠を読み続ける。接続が終わると戻る。
func (m *Mux) Run() {
	defer m.shutdown()
	for {
		f, err := m.peer.Read()
		if err != nil {
			m.ending.Lost()
			return
		}
		switch f.Type {
		case domain.KindBye:
			m.ending.PeerHungUp()
			return
		case domain.KindOpen:
			if f.ID.StartedBy(m.caller) {
				continue
			}
			flow := domain.NewStreamFlow(f.ID, m.peer.Write)
			m.mu.Lock()
			m.theirs[f.ID] = flow
			m.mu.Unlock()
			go m.handle(f, flow)
		default:
			m.mu.Lock()
			flows := m.theirs
			if f.ID.StartedBy(m.caller) {
				flows = m.ours
			}
			flow := flows[f.ID]
			m.mu.Unlock()
			if flow == nil {
				continue // 終わった流れの残り
			}
			flow.Receive(f) // ここでは待たない
		}
	}
}

func (m *Mux) shutdown() {
	_ = m.peer.Close()
	m.mu.Lock()
	m.closed = true
	for _, flow := range m.ours {
		flow.Lost()
	}
	for _, flow := range m.theirs {
		flow.Lost()
	}
	m.ours, m.theirs = map[domain.StreamID]*domain.StreamFlow{}, map[domain.StreamID]*domain.StreamFlow{}
	m.mu.Unlock()
	close(m.done)
}

// handle は相手が始めた流れを、依頼の種類の処理先に渡す。
func (m *Mux) handle(open *domain.Frame, flow *domain.StreamFlow) {
	defer m.finish(open.ID, flow)
	st := domain.NewReceived(open, flow)
	h, ok := m.handlers[open.Op]
	if !ok {
		st.Finish(0, "", "", unknownOp(open.Op))
		return
	}
	h(st)
}

func unknownOp(op string) string { return "知らない依頼です: " + op }

// start はこの側から流れを始める。
func (m *Mux) start() (domain.StreamID, *domain.StreamFlow, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return 0, nil, errors.New("通話は終わっています")
	}
	id := m.nextID
	m.nextID = id.Next()
	flow := domain.NewStreamFlow(id, m.peer.Write)
	m.ours[id] = flow
	return id, flow, nil
}

func (m *Mux) finish(id domain.StreamID, flow *domain.StreamFlow) {
	flow.Finish()
	m.mu.Lock()
	defer m.mu.Unlock()
	flows := m.theirs
	if id.StartedBy(m.caller) {
		flows = m.ours
	}
	if flows[id] == flow {
		delete(flows, id)
	}
}
