// Package domain は、相手から頼まれたコマンドの実行の決まり（終了コード・作業ディレクトリ・入出力）を定める。
package domain

// ExitStatus は run の結果の数。コマンドが終わればその終了コード、そうでなければ次のどれか。
type ExitStatus int

const (
	Success       ExitStatus = 0
	Denied        ExitStatus = 126      // 許していない
	CannotStart   ExitStatus = 127      // 起動できない
	Canceled      ExitStatus = 130      // 取り消した
	Signaled      ExitStatus = 128 + 15 // シグナルで終わった（シグナルの種類によらない）
	NaisenFailure ExitStatus = 255      // naisen の失敗と、終了コードを得られないとき
)

// Ended は、起動したプロセスの終わり方。
type Ended struct {
	Exited   bool // 終了コードかシグナルで終わったと分かったか（出力を写し終えられないときなどは false）
	Signaled bool
	Code     int
}

// Execution は、受ける側の1回の実行。始める前 → 実行中 → 終わり と進む。
type Execution struct {
	state    executionState
	canceled bool
	status   ExitStatus
}

type executionState int

const (
	starting executionState = iota
	running
	finished
)

// Refuse は、permission が断ったときの終わり。
func (e *Execution) Refuse() ExitStatus { return e.finish(Denied) }

// FailToLaunch は、起動できなかったときの終わり。
func (e *Execution) FailToLaunch() ExitStatus { return e.finish(CannotStart) }

// FailToPrepare は、標準入力の口を作れなかったときの終わり。
func (e *Execution) FailToPrepare() ExitStatus { return e.finish(NaisenFailure) }

// Launch は、起動できたことを記録する。
func (e *Execution) Launch() {
	if e.state == starting {
		e.state = running
	}
}

// Cancel は、取り消されたことを記録する。どう終わっても結果は Canceled になる。
func (e *Execution) Cancel() { e.canceled = true }

// WasCanceled は、取り消されたかを返す。
func (e *Execution) WasCanceled() bool { return e.canceled }

// Exit は、プロセスの終わり方から結果の数を決める。
func (e *Execution) Exit(end Ended) ExitStatus {
	switch {
	case e.canceled:
		return e.finish(Canceled)
	case !end.Exited:
		return e.finish(NaisenFailure)
	case end.Signaled:
		return e.finish(Signaled)
	}
	return e.finish(ExitStatus(end.Code))
}

// finish は最初に決まった結果だけを残す。
func (e *Execution) finish(s ExitStatus) ExitStatus {
	if e.state != finished {
		e.state, e.status = finished, s
	}
	return e.status
}
