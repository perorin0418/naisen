package domain

import (
	"crypto/sha256"
	"testing"
)

const sampleChecksums = `bdd3bab514303f819b74f0ae5745bb6dd35d0dbeba7a0a9f38c99800bc6c88f3  naisen_0.1.0_darwin_amd64.tar.gz
5f3677ec262838549ed012a7cdee929ff1504e22391476420b399990907af684  naisen_0.1.0_linux_amd64.tar.gz
ec70d400a32cc858c554d4db23ceb97ac6475447e530cd6057dbb1a93249cd1a  naisen_0.1.0_linux_arm64.tar.gz
f5709c7b26780290f2d43e0eba4a2fd751a042eedbad8e656cbdeee9e353a257  naisen_0.1.0_windows_amd64.zip
`

func TestPickAsset(t *testing.T) {
	for _, c := range []struct{ goos, goarch, asset string }{
		{"linux", "amd64", "naisen_0.1.0_linux_amd64.tar.gz"},
		{"linux", "arm64", "naisen_0.1.0_linux_arm64.tar.gz"},
		{"windows", "amd64", "naisen_0.1.0_windows_amd64.zip"},
	} {
		rel, err := PickRelease([]byte(sampleChecksums), c.goos, c.goarch)
		if err != nil {
			t.Fatalf("%s/%s: %v", c.goos, c.goarch, err)
		}
		if string(rel.Asset) != c.asset || rel.Version != "v0.1.0" || len(rel.Sum) != sha256.Size {
			t.Errorf("%s/%s: %+v", c.goos, c.goarch, rel)
		}
	}
	if _, err := PickRelease([]byte(sampleChecksums), "windows", "arm64"); err == nil {
		t.Error("無いファイルでエラーにならない")
	}
}

func TestCompareVersions(t *testing.T) {
	for _, c := range []struct {
		a, b  string
		cmp   int
		known bool
	}{
		{"v0.1.0", "v0.1.0", 0, true},
		{"v0.1.0", "v0.2.0", -1, true},
		{"v0.10.0", "v0.9.9", 1, true},
		{"v1.0.0", "v0.99.99", 1, true},
		{"v0.2.0-0.20261101000000-abcdef", "v0.2.0", 0, true},
		{"(devel)", "v0.1.0", 0, false},
		{"v0.1", "v0.1.0", 0, false},
	} {
		cmp, known := ReleaseVersion(c.a).Compare(ReleaseVersion(c.b))
		if cmp != c.cmp || known != c.known {
			t.Errorf("Compare(%q, %q) = %d, %v", c.a, c.b, cmp, known)
		}
	}
}
