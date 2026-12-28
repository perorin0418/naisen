package domain

import (
	"bytes"
	"encoding/json"
	"testing"
)

// 使わない項目でも、型の違うヘッダーの枠は読めない。
func TestDecodeFrameChecksEveryField(t *testing.T) {
	for _, c := range []struct {
		header string
		ok     bool
	}{
		{`{"t":"data","id":1}`, true},
		{`{"t":"data","id":1,"hello":{"version":3,"number":1,"limits":{"ops":null}}}`, true},
		{`{"t":"data","id":1,"unknown":1}`, true},
		{`{"t":"data","id":"1"}`, false},
		{`{"t":"data","id":1,"hello":1}`, false},
		{`{"t":"data","id":1,"hello":{"version":"3"}}`, false},
		{`{"t":"data","id":1,"hello":{"limits":{"ops":"run"}}}`, false},
	} {
		b, err := Encode(json.RawMessage(c.header), []byte("x"))
		if err != nil {
			t.Fatal(err)
		}
		f, err := DecodeFrame(bytes.NewReader(b))
		if (err == nil) != c.ok {
			t.Errorf("%s: err=%v（期待 読める=%v）", c.header, err, c.ok)
		}
		if err == nil && (f.Type != KindData || f.ID != 1 || string(f.Data) != "x") {
			t.Errorf("%s: %+v", c.header, f)
		}
	}
}
