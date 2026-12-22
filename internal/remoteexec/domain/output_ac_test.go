package domain

import (
	"bytes"
	"testing"
)

// 受入基準 AC-0004-18〜21（FEAT-0004-RUN の文字コードの変換）のテスト。

// cp932 は「日本語」の 3 文字だけを知る CP932。直せないときは元のバイトを返す（本物の winCP は、変換の API が誤りを返したときだけそうする）。
type cp932 struct{}

func (cp932) IsLead(b byte) bool { return b >= 0x81 && b <= 0x9f || b >= 0xe0 && b <= 0xfc }
func (cp932) Decode(p []byte) []byte {
	known := map[string]string{"\x93\xfa": "日", "\x96\x7b": "本", "\x8c\xea": "語"}
	var out []byte
	for i := 0; i < len(p); i += 2 {
		if i+1 >= len(p) || known[string(p[i:i+2])] == "" {
			return p
		}
		out = append(out, known[string(p[i:i+2])]...)
	}
	return out
}

// noCP は何も直せず、元のバイトを返す変換。
type noCP struct{ cp932 }

func (noCP) Decode(p []byte) []byte { return p }

// convert は chunks を順に書いて終え、出たものを返す。
func convert(cp CodePage, chunks ...string) string {
	var b bytes.Buffer
	w := NewOutputText(&b, cp)
	for _, c := range chunks {
		w.Write([]byte(c))
	}
	w.Flush()
	return b.String()
}

// convertSplit は in を、文字の途中も含むすべての場所で 2 つに分けて書き、どれも「日本語」になるかを見る。
func convertSplit(t *testing.T, in string) {
	t.Helper()
	for i := 0; i <= len(in); i++ {
		got := convert(cp932{}, in[:i], in[i:])
		t.Logf("実際: %d バイト目で分けたときの出力=%q", i, got)
		if got != "日本語" {
			t.Errorf("%q を %d バイト目で分けた: %q", in, i, got)
		}
	}
}

func TestAC_0004_18_Encode(t *testing.T) { convertSplit(t, "日本語") }

func TestAC_0004_19_Encode(t *testing.T) { convertSplit(t, "\x93\xfa\x96\x7b\x8c\xea") }

func TestAC_0004_20_Encode(t *testing.T) {
	got := convert(cp932{}, "\x93")
	t.Logf("実際: 出力=%q", got)
	if got != "\x93" {
		t.Errorf("持ち越した 1 バイトがそのまま出ない: %q", got)
	}
}

func TestAC_0004_21_Encode(t *testing.T) {
	for _, c := range []struct {
		chunks []string
		want   string
	}{
		{[]string{"\x93\xfa\x96\x7b"}, "\x93\xfa\x96\x7b"},
		{[]string{"\x93", "\xfa"}, "\x93\xfa"},
		{[]string{"\xff\xfe"}, "\xff\xfe"},
	} {
		got := convert(noCP{}, c.chunks...)
		t.Logf("実際: %q の出力=%q", c.chunks, got)
		if got != c.want {
			t.Errorf("%q が元のバイトのまま出ない: %q", c.chunks, got)
		}
	}
}
