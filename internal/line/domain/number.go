// Package domain は、内線（電話）の決まり（番号・取り交わし・着信の確かめ・電話帳・通話の終わり方）を定める。
package domain

import (
	"fmt"
	"strconv"
	"strings"
)

// Number は内線の番号（1〜49）。
type Number int

const (
	MinNumber Number = 1
	MaxNumber Number = 49
	basePort         = 7650
)

// Valid は、番号として使えるかを返す。
func (n Number) Valid() bool { return n >= MinNumber && n <= MaxNumber }

// Port は、番号 n の内線が待ち受けるポート（TCP と UDP）。
func (n Number) Port() int { return basePort + int(n) }

// ParseTarget は「番号」「番号@ホスト」「@ホスト」を分ける。番号を省けば 0。
func ParseTarget(s string) (Number, string, error) {
	num, host, _ := strings.Cut(s, "@")
	n := Number(0)
	if num != "" {
		v, err := strconv.Atoi(num)
		if err != nil || !Number(v).Valid() {
			return 0, "", fmt.Errorf("番号は %d〜%d の数字です: %s", MinNumber, MaxNumber, num)
		}
		n = Number(v)
	}
	return n, host, nil
}

// NumberReservation は、このマシンの中で番号を確保する口。
type NumberReservation interface {
	// Reserve は番号 n を確保する。取れなければ理由を返す。release は、電話が終わったときに放す。
	Reserve(n Number) (release func(), err error)
}
