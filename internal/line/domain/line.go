package domain

import (
	"fmt"
	"strings"
	"time"
)

// 取り交わしの期限。
const (
	DialTimeout  = 5 * time.Second              // 発信側が TCP でつなぐ
	RingTimeout  = 15 * time.Minute             // 着信の確かめ
	ReplyTimeout = RingTimeout + 15*time.Second // 発信側が応答を待つ
	HelloTimeout = 10 * time.Second             // 着信側が最初の枠を待つ
	BusyTimeout  = 5 * time.Second              // 話し中の断りと、問い合わせの答えを書く
)

// LineState は待ち受けの内線の状態。
type LineState int

const (
	Waiting LineState = iota // 着信を待っている
	Ringing                  // 呼び出し中（着信の確かめ）
	InCall                   // 通話中
	Closed                   // 待ち受けをやめた
)

// AnswerMode は着信の取り方。
type AnswerMode bool

const (
	ByHand AnswerMode = false // 画面でたずねる
	ByAuto AnswerMode = true  // 自動で取る（--auto。AutoAnswer）
)

func (m AnswerMode) String() string {
	if m == ByAuto {
		return "自動"
	}
	return "手で取る"
}

// AutoAnswer は、自動で取る内線が画面に必ず出す知らせ。
type AutoAnswer struct {
	Number      Number
	InContainer bool
}

// Announce は、起動のときに出す知らせ。
func (a AutoAnswer) Announce() []string {
	notices := []string{"自動で取ります（このポートに届く誰からの着信も、確かめずに受けます）"}
	if a.InContainer {
		notices = append(notices, fmt.Sprintf("ホストからかけるには、このコンテナをポート %d を公開して作ってください（koya なら -p 127.0.0.1:%d:%d）",
			a.Number.Port(), a.Number.Port(), a.Number.Port()))
	}
	return notices
}

// Accepted は、着信 h を受けたときに出す知らせ。
func (a AutoAnswer) Accepted(h *CallInfo) string {
	return fmt.Sprintf("自動で着信を受けました: %s@%s（番号 %d、作業ディレクトリ %s）", h.User, h.Host, h.Number, h.Cwd)
}

// Line は1つの待ち受けの内線。同時に通話する相手は1つだけ。
type Line struct {
	Number Number
	Mode   AnswerMode
	Once   bool // 1回通話したら終わる（--once）

	state LineState
}

// State は今の状態。
func (l *Line) State() LineState { return l.state }

// Busy は、着信を受けられない（呼び出し中か通話中）かを返す。
func (l *Line) Busy() bool { return l.state == Ringing || l.state == InCall }

// Ring は、着信の確かめを始める。待っているときだけできる。
func (l *Line) Ring() bool {
	if l.state != Waiting {
		return false
	}
	l.state = Ringing
	return true
}

// Answer は、着信を受けて通話を始める。
func (l *Line) Answer() {
	if l.state == Ringing {
		l.state = InCall
	}
}

// Release は、断った・失敗した・通話が終わったときに待ち受けへ戻る。--once なら、通話の後は待ち受けをやめる。
func (l *Line) Release() {
	if l.state == InCall && l.Once {
		l.state = Closed
		return
	}
	l.state = Waiting
}

// BindAddress は待ち受けのアドレスを決める。bind は --bind か NAISEN_BIND の値。
func BindAddress(bind string, mode AnswerMode, inContainer bool) string {
	if bind != "" {
		return bind
	}
	if mode == ByAuto && inContainer {
		// コンテナの中の 127.0.0.1 には、ポートを公開してもホストから届かない
		return "0.0.0.0"
	}
	return "127.0.0.1"
}

// Answering は、着信の確かめの答え。
type Answering int

const (
	AskAgain Answering = iota // y でも n でもない
	Accept
	Decline
)

// ParseAnswer は、着信の確かめで入力された行を読む。
func ParseAnswer(line string) Answering {
	switch strings.ToLower(strings.TrimSpace(line)) {
	case "y", "yes":
		return Accept
	case "n", "no", "":
		return Decline
	}
	return AskAgain
}

// 断った理由（発信側に表示される）。
const (
	Declined   = "受けてもらえませんでした"
	NoResponse = "応答がありませんでした"
	BusyReason = "話し中です"
)
