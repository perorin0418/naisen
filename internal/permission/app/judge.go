// Package app は、相手にできることの限りの判断を、ほかのコンテキストに貸す。
package app

import "github.com/perorin0418/naisen/internal/permission/domain"

// Judge は、相手から来た依頼を通すかを、起動のときに決まった限りで判断する。
type Judge struct{ policy *domain.AccessPolicy }

// NewJudge は --allow と --allow-cmd から Judge を作る。どちらも空なら何でも許す。windows は、この側が Windows か。
func NewJudge(allow string, cmds []string, windows bool) (*Judge, error) {
	p, err := domain.Declare(allow, cmds, windows)
	if err != nil {
		return nil, err
	}
	return &Judge{policy: p}, nil
}

// Limited は、何かを限っているかを返す。
func (j *Judge) Limited() bool { return j.policy != nil }

// Grant は相手に知らせる形にする。nil なら限らない。
func (j *Judge) Grant() *domain.Grant { return j.policy.Grant() }

// Run は、相手のコマンドの実行を許すかを確かめる。許さないときは、その理由を返す（ほかの判断も同じ）。
func (j *Judge) Run() error { return j.policy.Check(domain.Run) }

// Send は、相手がこの側にファイルを置くことを許すかを確かめる。
func (j *Judge) Send() error { return j.policy.Check(domain.Send) }

// Get は、相手がこの側のファイルを受け取ることを許すかを確かめる。
func (j *Judge) Get() error { return j.policy.Check(domain.Get) }

// List は、相手がこの側のディレクトリの一覧を見ることを許すかを確かめる。
func (j *Judge) List() error { return j.policy.Check(domain.Ls) }

// Forward は、相手のためにこの側から TCP でつなぐことを許すかを確かめる。
func (j *Judge) Forward() error { return j.policy.Check(domain.Forward) }

// Command は、頼まれたコマンドラインを、許されたコマンドなら語に分けて返す。限っていなければ nil, nil を返す。
func (j *Judge) Command(cmdline string) (domain.CommandWords, error) {
	return j.policy.Command(cmdline)
}
