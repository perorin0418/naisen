package domain

import (
	"bytes"
	"errors"
	"testing"
	"testing/iotest"
)

// AC-0001-13-CONFIRM: 確認コードは、乱数の前を 0 で埋めた 4 桁にする。
func TestConfirmCodeIsZeroPadded(t *testing.T) {
	got := NewConfirmCode(bytes.NewReader([]byte{0x00, 0x07}))
	t.Logf("実際: 確認コード=%q", got)
	if got != "0007" {
		t.Fatalf("確認コード: %q（期待 0007）", got)
	}
}

// 乱数が取れなければ 0000 にする（INV-0105）。
func TestConfirmCodeWithoutRandom(t *testing.T) {
	if got := NewConfirmCode(iotest.ErrReader(errors.New("乱数が無い"))); got != "0000" {
		t.Fatalf("確認コード: %q（期待 0000）", got)
	}
}
