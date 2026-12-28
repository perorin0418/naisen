// Package infra は、self-update のための HTTP の取得・配布ファイルの展開・実行ファイルの置き換え。
package infra

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/perorin0418/naisen/internal/selfupdate/domain"
)

// DefaultReleaseURL はリリースの取得元の既定（GitHub Releases。GitHub API は使わない）。
const DefaultReleaseURL = "https://github.com/perorin0418/naisen/releases"

// HTTP はリリースを HTTP で取る。
type HTTP struct {
	Version domain.ReleaseVersion // 今の版（User-Agent に入れる）

	base   string
	client *http.Client
}

// NewHTTP は、取得元（環境変数 NAISEN_RELEASE_URL、無ければ DefaultReleaseURL）から取る HTTP を作る。
func NewHTTP(version domain.ReleaseVersion) *HTTP {
	base := strings.TrimRight(os.Getenv("NAISEN_RELEASE_URL"), "/")
	if base == "" {
		base = DefaultReleaseURL
	}
	return &HTTP{Version: version, base: base, client: &http.Client{Timeout: 10 * time.Minute}}
}

// Checksums は、版 want（空なら最新版）の checksums.txt を取る。
func (h *HTTP) Checksums(ctx context.Context, want domain.ReleaseVersion) ([]byte, error) {
	url := h.base + "/latest/download/checksums.txt"
	if want != "" {
		url = h.base + "/download/" + string(want) + "/checksums.txt"
	}
	return h.get(ctx, url, 1<<20)
}

// Asset は、リリース rel の配布ファイルを取る。
func (h *HTTP) Asset(ctx context.Context, rel *domain.Release) ([]byte, error) {
	return h.get(ctx, h.base+"/download/"+string(rel.Version)+"/"+string(rel.Asset), 200<<20)
}

func (h *HTTP) get(ctx context.Context, url string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "naisen/"+string(h.Version))
	resp, err := h.client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, errors.New("取り消しました")
		}
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: %s", url, resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("%s: 大きすぎます", url)
	}
	return data, nil
}
