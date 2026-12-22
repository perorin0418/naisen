package app

// 操作口が決める終了コード。run の結果の数は remote-exec が決める。
const (
	NoPhone    = 255 // 使う電話を選べない・電話につながらない
	ForcedExit = 130 // 2回目の Ctrl-C で、待たずに終わる
)
