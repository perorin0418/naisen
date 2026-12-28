package infra

import (
	"os"
	"os/user"
	"runtime"

	"github.com/perorin0418/naisen/internal/line/domain"
)

// LocalInfo はこの側の情報を作る。
func LocalInfo() domain.CallInfo {
	h := domain.CallInfo{Version: domain.Version, OS: runtime.GOOS, Profile: os.Getenv("KOYA_PROFILE")}
	h.Host, _ = os.Hostname()
	if u, err := user.Current(); err == nil {
		h.User = u.Username
	}
	h.Cwd = WorkDir()
	return h
}

// WorkDir は今の作業ディレクトリを返す。分からなければ空。
func WorkDir() string {
	dir, _ := os.Getwd()
	return dir
}

// HostEnv は、かける先のホストの指定（環境変数 NAISEN_HOST）。
func HostEnv() string { return os.Getenv("NAISEN_HOST") }

// BindEnv は、待ち受けのアドレスの指定（環境変数 NAISEN_BIND）。
func BindEnv() string { return os.Getenv("NAISEN_BIND") }

// InContainer はコンテナの中で動いているかを返す。
func InContainer() bool {
	if os.Getenv("container") != "" {
		return true
	}
	for _, p := range []string{"/.dockerenv", "/run/.containerenv"} {
		if _, err := os.Stat(p); err == nil {
			return true
		}
	}
	return false
}
