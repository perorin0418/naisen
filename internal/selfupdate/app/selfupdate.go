// Package app は、self-update の手順（リリースを決め、取って確かめ、実行中の naisen を置き換える）。
package app

import (
	"context"
	"fmt"

	"github.com/perorin0418/naisen/internal/selfupdate/domain"
)

// Source はリリースの取得元。
type Source interface {
	Checksums(ctx context.Context, want domain.ReleaseVersion) ([]byte, error)
	Asset(ctx context.Context, rel *domain.Release) ([]byte, error)
}

// Archive は配布ファイルを開く口。
type Archive interface {
	Extract(asset domain.AssetName, data []byte) ([]byte, error)
}

// Executable は実行中の naisen のファイル。
type Executable interface {
	Path() (string, error)
	Replace(exe string, bin []byte) error
}

// SelfUpdate は、この OS・CPU 用の naisen を取ってきて、実行中の naisen を置き換える。
type SelfUpdate struct {
	Source       Source
	Archive      Archive
	Executable   Executable
	GOOS, GOARCH string
	// Fetching は、配布ファイルを取り始めるときに呼ばれる。
	Fetching func(asset string)
}

// Options は self-update の指定。
type Options struct {
	Current domain.ReleaseVersion // 今の版
	Version string                // --version の版（v は省ける。空なら最新版）
	Check   bool                  // 調べるだけで、置き換えない（--check）
	Force   bool                  // 今の版と同じでも置き換える（-f）
}

// Outcome は self-update の結果。Replaced・Latest・Available・SameAsNow・NewerThan のどれか1つが true になる。
type Outcome struct {
	Replaced  bool // 置き換えた
	Latest    bool // --check: 今の版が最新
	Available bool // --check: 新しい版がある（比べられないときも）
	SameAsNow bool // 今の版と同じなので置き換えない
	NewerThan bool // 今の版のほうがリリースより新しいので置き換えない

	Release domain.ReleaseVersion
	Exe     string // 置き換えたファイル
}

// ReplaceError は、置き換えられなかったことを表す。
type ReplaceError struct {
	Exe string
	Err error
}

func (e *ReplaceError) Error() string {
	return fmt.Sprintf("%s を置き換えられません: %v", e.Exe, e.Err)
}
func (e *ReplaceError) Unwrap() error { return e.Err }

// Do は o のとおりに更新する。
func (s *SelfUpdate) Do(ctx context.Context, o Options) (*Outcome, error) {
	u := &domain.Update{Current: o.Current, Wanted: domain.WantedVersion(o.Version), Check: o.Check, Force: o.Force}
	out, err := s.do(ctx, u)
	if err != nil {
		u.Fail()
		return nil, err
	}
	return out, nil
}

func (s *SelfUpdate) do(ctx context.Context, u *domain.Update) (*Outcome, error) {
	rel, err := s.resolve(ctx, u.Wanted)
	if err != nil {
		return nil, err
	}
	d := u.Found(rel)
	if d != domain.Replace {
		return &Outcome{
			Latest: d == domain.Latest, Available: d == domain.Available,
			SameAsNow: d == domain.SameAsNow, NewerThan: d == domain.NewerThan,
			Release: rel.Version,
		}, nil
	}
	exe, err := s.Executable.Path()
	if err != nil {
		return nil, fmt.Errorf("実行中の naisen の場所が分かりません: %v", err)
	}
	s.Fetching(string(rel.Asset))
	bin, err := s.fetch(ctx, rel)
	if err != nil {
		return nil, err
	}
	u.Verified()
	if err := s.Executable.Replace(exe, bin); err != nil {
		return nil, &ReplaceError{Exe: exe, Err: err}
	}
	u.Replaced()
	return &Outcome{Replaced: true, Release: rel.Version, Exe: exe}, nil
}

// resolve は checksums.txt から、この OS・CPU 用の配布ファイルと版を決める。want が空なら最新版。
func (s *SelfUpdate) resolve(ctx context.Context, want domain.ReleaseVersion) (*domain.Release, error) {
	body, err := s.Source.Checksums(ctx, want)
	if err != nil {
		if want != "" {
			return nil, fmt.Errorf("版 %s のリリースを取れません: %w", want, err)
		}
		return nil, fmt.Errorf("最新版のリリースを取れません: %w", err)
	}
	return domain.PickRelease(body, s.GOOS, s.GOARCH)
}

// fetch は配布ファイルを取り、SHA-256 を確かめて、中の naisen の中身を返す。
func (s *SelfUpdate) fetch(ctx context.Context, rel *domain.Release) ([]byte, error) {
	data, err := s.Source.Asset(ctx, rel)
	if err != nil {
		return nil, fmt.Errorf("%s を取れません: %w", rel.Asset, err)
	}
	if err := rel.Verify(data); err != nil {
		return nil, err
	}
	bin, err := s.Archive.Extract(rel.Asset, data)
	if err != nil {
		return nil, fmt.Errorf("%s から naisen を取り出せません: %w", rel.Asset, err)
	}
	return bin, nil
}
