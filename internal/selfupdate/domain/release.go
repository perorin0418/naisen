// Package domain は、self-update の決まり（版の比べ方・配布ファイルの名前と確かめの値・置き換えるかの判断）を定める。
//
// 配布ファイルは naisen_<版>_<OS>_<CPU>.tar.gz（Windows は .zip）で名前に版が入るため、
// checksums.txt から最新版とファイル名を決める。
package domain

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// ReleaseVersion はリリースの版（v0.2.0 など）。
type ReleaseVersion string

// WantedVersion は --version に書いた版。v が無ければ補う。空なら最新版。
func WantedVersion(s string) ReleaseVersion {
	if s != "" && !strings.HasPrefix(s, "v") {
		s = "v" + s
	}
	return ReleaseVersion(s)
}

// AssetName は配布ファイルの名前（naisen_0.2.0_linux_amd64.tar.gz など）。
type AssetName string

// IsZip は、zip の配布ファイルか（そうでなければ tar.gz）を返す。
func (n AssetName) IsZip() bool { return strings.HasSuffix(string(n), ".zip") }

// BinaryName は、配布ファイルの中の naisen の名前。
func (n AssetName) BinaryName() string {
	if n.IsZip() {
		return "naisen.exe"
	}
	return "naisen"
}

// Checksum は配布ファイルの SHA-256。
type Checksum []byte

// Release は、この OS・CPU 用の配布ファイル。
type Release struct {
	Version ReleaseVersion
	Asset   AssetName
	Sum     Checksum
}

// Verify は、取ってきた中身 data が checksums.txt の値と合うかを確かめる。
func (r *Release) Verify(data []byte) error {
	got := sha256.Sum256(data)
	if !bytes.Equal(got[:], r.Sum) {
		return fmt.Errorf("%s の SHA-256 が checksums.txt と合いません（%x）", r.Asset, got)
	}
	return nil
}

// PickRelease は checksums.txt の中身から、goos・goarch 用の配布ファイルの行を選ぶ。
func PickRelease(checksums []byte, goos, goarch string) (*Release, error) {
	ext := `\.tar\.gz`
	if goos == "windows" {
		ext = `\.zip`
	}
	re := regexp.MustCompile(`^naisen_([^_]+)_` + regexp.QuoteMeta(goos) + `_` + regexp.QuoteMeta(goarch) + ext + `$`)
	sc := bufio.NewScanner(bytes.NewReader(checksums))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) != 2 {
			continue
		}
		name := strings.TrimPrefix(f[1], "*")
		m := re.FindStringSubmatch(name)
		if m == nil {
			continue
		}
		sum, err := hex.DecodeString(f[0])
		if err != nil || len(sum) != sha256.Size {
			return nil, fmt.Errorf("checksums.txt の %s の行が読めません", name)
		}
		return &Release{Version: ReleaseVersion("v" + m[1]), Asset: AssetName(name), Sum: Checksum(sum)}, nil
	}
	return nil, fmt.Errorf("リリースに %s/%s 用のファイルがありません", goos, goarch)
}

// Compare は vX.Y.Z の形の版を比べる（a<b なら負、a==b なら 0、a>b なら正）。
// どちらかが版の形でなければ（(devel) など）known=false を返す。
// v0.2.0-0.20261101-abcdef のような go install の仮の版は、- より前の数字だけで比べる。
func (a ReleaseVersion) Compare(b ReleaseVersion) (cmp int, known bool) {
	pa, ok1 := a.numbers()
	pb, ok2 := b.numbers()
	if !ok1 || !ok2 {
		return 0, false
	}
	for i := range pa {
		if pa[i] != pb[i] {
			if pa[i] < pb[i] {
				return -1, true
			}
			return 1, true
		}
	}
	return 0, true
}

func (a ReleaseVersion) numbers() ([3]int, bool) {
	var v [3]int
	s := strings.TrimPrefix(string(a), "v")
	if i := strings.IndexAny(s, "-+"); i >= 0 {
		s = s[:i]
	}
	parts := strings.Split(s, ".")
	if len(parts) != 3 {
		return v, false
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return v, false
		}
		v[i] = n
	}
	return v, true
}
