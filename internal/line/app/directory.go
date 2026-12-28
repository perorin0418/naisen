package app

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/perorin0418/naisen/internal/line/domain"
)

// discoverWait は、ブロードキャストの問い合わせの返事を待つ時間。
const discoverWait = 800 * time.Millisecond

// Directory は電話帳（naisen list）を引く。
type Directory struct {
	Net         Network
	Screen      *Screen
	InContainer bool
	HostEnv     string // 環境変数 NAISEN_HOST の値
}

// List は電話帳を画面に出す。host を指定すると（空でなければ）そのホストだけ、local ならホストの候補だけを調べる。
// 終了コードを返す。
func (d *Directory) List(host string, local bool) int {
	ctx := context.Background()
	hosts := domain.HostCandidates(host, d.HostEnv, d.InContainer)
	var wg sync.WaitGroup
	var tcp, udp []*domain.CallInfo
	wg.Add(1)
	go func() { defer wg.Done(); tcp = phonebook(ctx, d.Net, hosts) }()
	if !local && host == "" {
		wg.Add(1)
		go func() { defer wg.Done(); udp = d.Net.Discover(ctx, discoverWait) }()
	}
	wg.Wait()
	dir := domain.NewDirectory(tcp, udp)
	if len(dir.Entries) == 0 {
		d.Screen.Error("内線が見つかりません")
		return 1
	}
	d.Screen.Table(dir.Rows())
	fmt.Fprintln(d.Screen.Out, "\nかけるには naisen call <かけ方>（例: naisen call "+dir.Entries[0].Target()+"）")
	return 0
}

// phonebook はホストの候補の番号 1〜49 に問い合わせ、見つかった内線を返す（Addr にホスト）。
// 同じ IP アドレスに解決される候補は1回だけ調べる。
func phonebook(ctx context.Context, net Network, hosts []string) []*domain.CallInfo {
	var mu sync.Mutex
	var wg sync.WaitGroup
	var found []*domain.CallInfo
	seenIP := map[string]bool{}
	for _, h := range hosts {
		ip, ok := net.Lookup(ctx, h)
		if !ok || seenIP[ip] {
			continue
		}
		seenIP[ip] = true
		for n := domain.MinNumber; n <= domain.MaxNumber; n++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				info, err := net.Probe(ctx, h, n)
				if err != nil {
					return
				}
				info.Number, info.Addr = n, h
				mu.Lock()
				found = append(found, info)
				mu.Unlock()
			}()
		}
	}
	wg.Wait()
	return found
}
