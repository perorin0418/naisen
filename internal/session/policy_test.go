package session

import (
	"bytes"
	"encoding/json"
	"io"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/perorin0418/naisen/internal/proto"
)

func TestSplitCommand(t *testing.T) {
	ok := map[string][]string{
		`git log -1`:             {"git", "log", "-1"},
		`  make   test `:         {"make", "test"},
		`echo 'a b' "c d"`:       {"echo", "a b", "c d"},
		`echo 'a;b|c' "x>y"`:     {"echo", "a;b|c", "x>y"},
		`echo a\ b`:              {"echo", "a b"},
		`echo "a\"b" "\$x"`:      {"echo", `a"b`, "$x"},
		`echo '$HOME' *.go ~`:    {"echo", "$HOME", "*.go", "~"},
		`echo ''`:                {"echo", ""},
		`git log --format=%h,%s`: {"git", "log", "--format=%h,%s"},
	}
	for in, want := range ok {
		if runtime.GOOS == "windows" && strings.Contains(in, `\`) {
			continue
		}
		got, err := SplitCommand(in)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("%q: %q %v（期待 %q）", in, got, err, want)
		}
	}
	for _, in := range []string{
		`git log; rm -rf x`, `ls | wc -l`, `cat < /etc/passwd`, `echo > x`, `a && b`, `echo $(id)`,
		"echo `id`", `echo "$HOME"`, "git log\nrm x", `echo 'open`, `echo "open`, `(ls)`,
	} {
		if got, err := SplitCommand(in); err == nil {
			t.Errorf("%q がエラーにならない: %q", in, got)
		}
	}
}

func TestParsePolicy(t *testing.T) {
	if p, err := ParsePolicy("", nil); p != nil || err != nil {
		t.Fatalf("何も指定しなければ nil: %v %v", p, err)
	}
	for _, c := range []struct {
		allow string
		cmds  []string
	}{
		{"run,delete", nil},      // 知らない名前
		{"none,run", nil},        // none とほかの名前
		{"get", []string{"git"}}, // --allow-cmd なのに run を許さない
		{"", []string{" "}},      // 空のコマンド
		{"", []string{"a|b"}},    // シェルの記号
	} {
		if _, err := ParsePolicy(c.allow, c.cmds); err == nil {
			t.Errorf("%q %q がエラーにならない", c.allow, c.cmds)
		}
	}
	// 相手に知らせる形。ops の null（限らない）と [] （何も許さない）を区別して届ける
	for _, c := range []struct {
		allow string
		cmds  []string
		want  string
	}{
		{"none", nil, `{"ops":[]}`},
		{"", []string{"git  log"}, `{"ops":null,"cmds":["git log"]}`},
		{"Get, run", []string{"make"}, `{"ops":["run","get"],"cmds":["make"]}`},
	} {
		p, err := ParsePolicy(c.allow, c.cmds)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := json.Marshal(p.Limits())
		if string(b) != c.want {
			t.Errorf("%q %q: %s（期待 %s）", c.allow, c.cmds, b, c.want)
		}
		var back proto.Limits
		_ = json.Unmarshal(b, &back)
		if DescribeLimits(&back) != DescribeLimits(p.Limits()) {
			t.Errorf("届いた後の表示が違う: %q と %q", DescribeLimits(&back), DescribeLimits(p.Limits()))
		}
	}
}

func TestPolicyCommand(t *testing.T) {
	p, err := ParsePolicy("", []string{"git status", "git log", "make"})
	if err != nil {
		t.Fatal(err)
	}
	for _, in := range []string{"git status", "git log -1 --oneline", "make", "make test"} {
		if _, err := p.command(in); err != nil {
			t.Errorf("%q が許されない: %v", in, err)
		}
	}
	for _, in := range []string{
		"git push", "git", "git -C /tmp log", "/tmp/make", "./make", "gitx status", "sh -c make",
		"git log; rm -rf /", "make | sh", "",
	} {
		if _, err := p.command(in); err == nil {
			t.Errorf("%q が許される", in)
		}
	}
}

// 制限は受ける側（相手から依頼が来る側）で効き、逆向きには効かない。
func TestPolicyInCall(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("sh を使う")
	}
	host, caller, err := pair(t, true)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	host.cwd = dir
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("A"), 0o644)
	host.Policy, err = ParsePolicy("run,get", []string{"echo hi", "cat"})
	if err != nil {
		t.Fatal(err)
	}

	run := func(s *Session, cmd string, stdin io.Reader) (int, string, error) {
		var out bytes.Buffer
		code, err := Run(client(s), cmd, "", stdin, &out, io.Discard, nil)
		return code, out.String(), err
	}
	// 許したコマンドはシェルを通さずに動く（引用符の中の記号は文字として渡る）
	if code, out, err := run(caller, `echo hi 'a|b' "$x"`, nil); err == nil || code != 126 {
		t.Fatalf("\"$x\" が通る: %d %q %v", code, out, err)
	}
	if code, out, err := run(caller, `echo hi 'a|b;c'`, nil); err != nil || code != 0 || out != "hi a|b;c\n" {
		t.Fatalf("許したコマンドが動かない: %d %q %v", code, out, err)
	}
	// 標準入力も渡る
	if code, out, err := run(caller, "cat", strings.NewReader("in\n")); err != nil || code != 0 || out != "in\n" {
		t.Fatalf("cat: %d %q %v", code, out, err)
	}
	// 許していないコマンド・シェルの記号は断る
	for _, cmd := range []string{"echo bye", "rm a.txt", "echo hi; rm a.txt", "cat a.txt | sh"} {
		if code, _, err := run(caller, cmd, nil); err == nil || code != 126 || !strings.Contains(err.Error(), "許して") && !strings.Contains(err.Error(), "使えません") {
			t.Fatalf("%q を断らない: %d %v", cmd, code, err)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "a.txt")); err != nil {
		t.Fatal("消された")
	}

	// get は許し、send・forward・一覧は許さない（get を許すので一覧は見せる）
	back := t.TempDir()
	if _, err := Get(client(caller), "a.txt", back, false, nil); err != nil {
		t.Fatalf("get が通らない: %v", err)
	}
	src := filepath.Join(back, "a.txt")
	if _, err := Send(client(caller), src, "b.txt", false, nil); err == nil || !strings.Contains(err.Error(), "send を許していません") {
		t.Fatalf("send を断らない: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "b.txt")); err == nil {
		t.Fatal("send で置かれた")
	}
	conn, other := net.Pipe()
	defer conn.Close()
	defer other.Close()
	if err := Forward(client(caller), conn, "127.0.0.1:1"); err == nil || !strings.Contains(err.Error(), "forward を許していません") {
		t.Fatalf("forward を断らない: %v", err)
	}
	if _, err := List(client(caller), ""); err != nil {
		t.Fatalf("get を許すのに一覧が見えない: %v", err)
	}

	// 逆向き（host から caller へ）は限らない
	if code, out, err := run(host, "echo a | tr a b", nil); err != nil || code != 0 || out != "b\n" {
		t.Fatalf("逆向きが限られている: %d %q %v", code, out, err)
	}

	// 何も許さない
	host.Policy, _ = ParsePolicy("none", nil)
	if code, _, err := run(caller, "echo hi", nil); err == nil || code != 126 {
		t.Fatalf("none で run を断らない: %d %v", code, err)
	}
	if _, err := List(client(caller), ""); err == nil || !strings.Contains(err.Error(), "ls を許していません") {
		t.Fatalf("none で一覧が見える: %v", err)
	}
	// 一覧だけを許す
	host.Policy, _ = ParsePolicy("ls", nil)
	if _, err := List(client(caller), ""); err != nil {
		t.Fatalf("ls を許すのに一覧が見えない: %v", err)
	}
	if _, err := Get(client(caller), "a.txt", t.TempDir(), false, nil); err == nil || !strings.Contains(err.Error(), "get を許していません") {
		t.Fatalf("ls だけなのに get が通る: %v", err)
	}
	if !strings.Contains(host.Status(), "相手がこちらでできること: ls\n") {
		t.Fatalf("状態に出ない: %s", host.Status())
	}
	// 通話はまだ使える
	if _, out, err := run(host, "echo ok", nil); err != nil || out != "ok\n" {
		t.Fatalf("その後の run が通らない: %q %v", out, err)
	}
}
