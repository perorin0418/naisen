package domain

// Update は1回の self-update。リリースを決める → 取る → 置き換える、と進む。
type Update struct {
	Current ReleaseVersion // 今の版
	Wanted  ReleaseVersion // --version の版（空なら最新版）
	Check   bool           // 調べるだけで、置き換えない（--check）
	Force   bool           // 今の版と同じでも置き換える（-f）

	state updateState
}

type updateState int

const (
	resolving updateState = iota
	downloading
	replacing
	updated
	notNeeded
	updateAvailable
	failed
)

// Decision は、見つけたリリースをどうするか。
type Decision int

const (
	Replace   Decision = iota // 取って置き換える
	Latest                    // --check: 今の版が最新
	Available                 // --check: 新しい版がある（比べられないときも）
	SameAsNow                 // 今の版と同じなので置き換えない
	NewerThan                 // 今の版のほうがリリースより新しいので置き換えない
)

// Found は、見つけたリリース rel をどうするかを決める。
func (u *Update) Found(rel *Release) Decision {
	cmp, known := u.Current.Compare(rel.Version)
	switch {
	case u.Check:
		if known && cmp >= 0 {
			u.state = notNeeded
			return Latest
		}
		u.state = updateAvailable
		return Available
	case !u.Force && known && cmp == 0:
		u.state = notNeeded
		return SameAsNow
	case !u.Force && known && cmp > 0 && u.Wanted == "":
		u.state = notNeeded
		return NewerThan
	}
	u.state = downloading
	return Replace
}

// Verified は、取ったファイルを確かめ終えたことを記録する。
func (u *Update) Verified() { u.state = replacing }

// Replaced は、置き換え終えたことを記録する。
func (u *Update) Replaced() { u.state = updated }

// Fail は、失敗したことを記録する。
func (u *Update) Fail() { u.state = failed }

// Done は、終わったか（置き換えた・要らなかった・失敗した）を返す。
func (u *Update) Done() bool { return u.state >= updated }
