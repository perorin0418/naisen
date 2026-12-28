package infra

import (
	"context"
	"io"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/perorin0418/naisen/internal/line/domain"
)

// dialIn は、発信 1 つを accept のとおりに受けるか断り、発信側の結果を返す。
func dialIn(t *testing.T, accept bool) (caller *domain.CallInfo, conn io.Closer, remote *domain.CallInfo, err error) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	got := make(chan *domain.CallInfo, 1)
	go func() {
		k, err := (&door{ln: ln}).Accept()
		if err != nil {
			got <- nil
			return
		}
		inc, err := k.Read()
		if err != nil {
			got <- nil
			return
		}
		if accept {
			_, _ = inc.Welcome(domain.CallInfo{Version: domain.Version, User: "host"})
		} else {
			inc.Reject(domain.Declined)
		}
		got <- inc.Info()
	}()
	c, remote, err := call(context.Background(), ln.Addr().String(), domain.CallInfo{Version: domain.Version, User: "koya", Code: "1234"}, nil)
	if err == nil {
		conn = c
	}
	return <-got, conn, remote, err
}

func TestAccept(t *testing.T) {
	caller, conn, remote, err := dialIn(t, true)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if caller == nil || caller.Code != "1234" || remote.User != "host" {
		t.Fatalf("情報が届かない: %+v %+v", caller, remote)
	}
}

func TestReject(t *testing.T) {
	if _, _, _, err := dialIn(t, false); err == nil || !strings.Contains(err.Error(), "受けてもらえません") {
		t.Fatalf("拒否が伝わらない: %v", err)
	}
}

func TestProbe(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		k, err := (&door{ln: ln}).Accept()
		if err != nil {
			return
		}
		inc, err := k.Read()
		if err != nil || !inc.Info().Probe {
			return
		}
		inc.ReplyInfo(domain.CallInfo{Version: domain.Version, Number: 3, User: "host", Busy: true})
	}()
	h, err := probe(context.Background(), ln.Addr().String())
	if err != nil || h.Number != 3 || !h.Busy {
		t.Fatalf("%+v %v", h, err)
	}
}

func TestDiscover(t *testing.T) {
	pc, err := net.ListenPacket("udp4", "127.0.0.1:7699")
	if err != nil {
		t.Skip("UDP 7699 が使えない:", err)
	}
	defer pc.Close()
	go serveDiscovery(pc, func() domain.CallInfo {
		return domain.CallInfo{Version: domain.Version, Number: 49, User: "u", Auto: true}
	})
	got := discover(context.Background(), 300*time.Millisecond, []net.IP{net.IPv4(127, 0, 0, 1)}, 49, 49)
	if len(got) != 1 || got[0].Number != 49 || got[0].Addr != "127.0.0.1" || !got[0].Auto {
		t.Fatalf("%+v", got)
	}
}
