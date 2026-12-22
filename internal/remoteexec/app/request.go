package app

import (
	"errors"
	"io"

	"github.com/perorin0418/naisen/internal/remoteexec/domain"
	transport "github.com/perorin0418/naisen/internal/transport/domain"
)

// NaisenFailure は、相手側の結果を得られなかったときの結果の数。
const NaisenFailure = domain.NaisenFailure

// ForcedExit は、2回目の Ctrl-C で待たずに終わるときの結果の数。
const ForcedExit = domain.Canceled

// Request は、相手側に頼むコマンドの実行。
type Request struct {
	Command        string
	Dir            string    // 相手側の作業ディレクトリ（空なら相手の内線の作業ディレクトリ）
	Stdin          io.Reader // nil なら標準入力は空にする
	Stdout, Stderr io.Writer
	Cancel         <-chan struct{} // 値が届くと、相手に取り消しを送る（Ctrl-C）
}

// JoinArgs は単発コマンドの引数を、相手側に頼む1行のコマンドラインにする。
func JoinArgs(args []string) string { return string(domain.JoinArgs(args)) }

// Do は相手側でコマンドを実行し、結果の数を返す。誤りがあるのに数が 0 なら NaisenFailure にする。
func (r *Request) Do(st *transport.Stream) (domain.ExitStatus, error) {
	if err := st.Open(Op, r.Command, r.Dir, "", false); err != nil {
		return NaisenFailure, err
	}
	stop := st.CancelOn(r.Cancel, nil)
	defer stop()
	defer st.StopSending()
	if r.Stdin != nil {
		go func() {
			_, _ = io.Copy(st.Writer(transport.KindStdin), r.Stdin)
			_ = st.End(transport.KindStdinEOF)
		}()
	} else {
		_ = st.End(transport.KindStdinEOF)
	}
	for {
		f, err := st.Next()
		if err != nil {
			return NaisenFailure, err
		}
		switch f.Type {
		case transport.KindStdout:
			_, _ = r.Stdout.Write(f.Data)
		case transport.KindStderr:
			_, _ = r.Stderr.Write(f.Data)
		case transport.KindResult:
			status := domain.ExitStatus(f.Code)
			if f.Err == "" {
				return status, nil
			}
			if status == domain.Success {
				status = NaisenFailure
			}
			return status, errors.New(f.Err)
		}
	}
}
