// Package domain は通話の通信路の決まり（枠・流量・流れ）を定める。接続そのものには触れない。
//
// 1つの枠は「ヘッダーの長さ(4バイト) + データの長さ(4バイト) + ヘッダー(JSON) + データ」。
// 内線どうしの間（TCP）と、通話中のプロセスと単発コマンドの間（制御ソケット）の両方で同じ形を使う。
// 通信路は、依頼の種類（Op）を中身の分からない名前として運び、何の仕事かは解釈しない。
package domain

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
)

// 枠の種類。
const (
	KindBye = "bye" // どちらからでも: 電話を切る（どの流れにも属さない）

	KindOpen      = "open"      // 流れの始まり（Op で依頼の種類を示す）
	KindStdin     = "stdin"     // 標準入力のデータ
	KindStdinEOF  = "stdin-eof" // 標準入力の終わり
	KindStdout    = "stdout"    // 標準出力のデータ
	KindStderr    = "stderr"    // 標準エラー出力のデータ
	KindTar       = "tar"       // tar 形式のデータ
	KindTarEOF    = "tar-eof"   // tar の終わり
	KindData      = "data"      // 中継するデータ（どちら向きも）
	KindDataEOF   = "data-eof"  // 中継する向きの終わり（TCP の片側の切断）
	KindCancel    = "cancel"    // 取り消し（Ctrl-C）
	KindResult    = "result"    // 結果（これで流れが終わる）
	KindWindowAck = "window"    // 流量: 受け取って処理した量（Win バイト）を相手に知らせ、その分だけ追加で送ってよいとする
)

// isData は、流量で数えるデータの枠かを返す。
func isData(kind string) bool {
	switch kind {
	case KindStdin, KindStdout, KindStderr, KindTar, KindData:
		return true
	}
	return false
}

// isRequesterFrame は、流れを始めた側が始まりの後に送る枠（取り消しを除く）かを返す。
func isRequesterFrame(kind string) bool {
	switch kind {
	case KindStdin, KindTar, KindData, KindStdinEOF, KindTarEOF, KindDataEOF:
		return true
	}
	return false
}

// Frame は1つの枠。
type Frame struct {
	Type  string   `json:"t"`
	ID    StreamID `json:"id,omitempty"`
	Op    string   `json:"op,omitempty"`
	Cmd   string   `json:"cmd,omitempty"`
	Dir   string   `json:"dir,omitempty"`
	Path  string   `json:"path,omitempty"`
	Force bool     `json:"force,omitempty"`
	Code  int      `json:"code,omitempty"`
	Err   string   `json:"err,omitempty"`
	Msg   string   `json:"msg,omitempty"`
	Win   int      `json:"win,omitempty"` // KindWindowAck: 追加で送ってよい量（バイト）

	Data []byte `json:"-"`
}

// IsData は、流量で数えるデータの枠かを返す。
func (f *Frame) IsData() bool { return isData(f.Type) }

// FromRequester は、流れを始めた側が始まりの後に送る枠（取り消しを除く）かを返す。
func (f *Frame) FromRequester() bool { return isRequesterFrame(f.Type) }

const (
	maxHeader = 1 << 20
	maxData   = 1 << 20
	// ChunkSize はデータを分けて送るときの1つの枠の大きさ。
	ChunkSize = 32 << 10
)

// EncodeFrame は枠をバイト列にする。
func EncodeFrame(f *Frame) ([]byte, error) { return Encode(f, f.Data) }

// Encode はヘッダー（JSON にする値）とデータを、1つの枠のバイト列にする。
func Encode(header any, data []byte) ([]byte, error) {
	h, err := json.Marshal(header)
	if err != nil {
		return nil, err
	}
	if len(data) > maxData {
		return nil, fmt.Errorf("データが大きすぎます（%d バイト）", len(data))
	}
	buf := make([]byte, 8, 8+len(h)+len(data))
	binary.BigEndian.PutUint32(buf[0:4], uint32(len(h)))
	binary.BigEndian.PutUint32(buf[4:8], uint32(len(data)))
	buf = append(buf, h...)
	return append(buf, data...), nil
}

// receivedFrame は、受け取った枠のヘッダーの形。通信路は hello を使わないが、型が違えば読めない枠として扱う。
type receivedFrame struct {
	Frame
	Hello *struct {
		Version int    `json:"version"`
		Number  int    `json:"number"`
		Probe   bool   `json:"probe"`
		Busy    bool   `json:"busy"`
		Auto    bool   `json:"auto"`
		Addr    string `json:"addr"`
		Host    string `json:"host"`
		User    string `json:"user"`
		Cwd     string `json:"cwd"`
		Profile string `json:"profile"`
		Code    string `json:"code"`
		OS      string `json:"os"`
		Limits  *struct {
			Ops  []string `json:"ops"`
			Cmds []string `json:"cmds"`
		} `json:"limits"`
	} `json:"hello"`
}

// DecodeFrame は r から枠を1つ読む。
func DecodeFrame(r io.Reader) (*Frame, error) {
	f := &receivedFrame{}
	data, err := Decode(r, f)
	if err != nil {
		return nil, err
	}
	f.Data = data
	return &f.Frame, nil
}

// Decode は r から枠を1つ読み、ヘッダーを header に入れて、データを返す（無ければ nil）。
func Decode(r io.Reader, header any) ([]byte, error) {
	var lens [8]byte
	if _, err := io.ReadFull(r, lens[:]); err != nil {
		return nil, err
	}
	hl := binary.BigEndian.Uint32(lens[0:4])
	dl := binary.BigEndian.Uint32(lens[4:8])
	if hl > maxHeader || dl > maxData {
		return nil, errors.New("フレームが大きすぎます（naisen 以外とつながっているかもしれません）")
	}
	body := make([]byte, int(hl)+int(dl))
	if _, err := io.ReadFull(r, body); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(body[:hl], header); err != nil {
		return nil, fmt.Errorf("フレームを読めません: %w", err)
	}
	if dl == 0 {
		return nil, nil
	}
	return body[hl:], nil
}
