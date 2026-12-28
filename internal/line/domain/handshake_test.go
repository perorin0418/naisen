package domain

import (
	"bytes"
	"encoding/json"
	"testing"

	transport "github.com/perorin0418/naisen/internal/transport/domain"
)

// 最初の枠は、使わない項目でも、型が違えば読めない。
func TestReadHandshakeChecksEveryField(t *testing.T) {
	for _, c := range []struct {
		header string
		ok     bool
	}{
		{`{"t":"hello","hello":{"version":3,"code":"0012"}}`, true},
		{`{"t":"hello","id":1,"win":1,"hello":{"version":3,"code":"0012"}}`, true},
		{`{"t":"hello","id":"1","hello":{"version":3}}`, false},
		{`{"t":"hello","win":"1","hello":{"version":3}}`, false},
		{`{"t":"hello","hello":{"version":3,"code":12}}`, false},
	} {
		b, err := transport.Encode(json.RawMessage(c.header), nil)
		if err != nil {
			t.Fatal(err)
		}
		f, err := ReadHandshake(bytes.NewReader(b))
		if (err == nil) != c.ok {
			t.Errorf("%s: err=%v（期待 読める=%v）", c.header, err, c.ok)
		}
		if err == nil && (f.Type != KindHello || f.Hello.Version != 3 || f.Hello.Code != "0012") {
			t.Errorf("%s: %+v", c.header, f)
		}
	}
}
