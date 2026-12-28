package domain

import (
	"encoding/json"
	"slices"
	"testing"
)

func TestSplitCommand(t *testing.T) {
	const windows = false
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
		got, err := Split(in, windows)
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("%q: %q %v（期待 %q）", in, got, err, want)
		}
	}
	for _, in := range []string{
		`git log; rm -rf x`, `ls | wc -l`, `cat < /etc/passwd`, `echo > x`, `a && b`, `echo $(id)`,
		"echo `id`", `echo "$HOME"`, "git log\nrm x", `echo 'open`, `echo "open`, `(ls)`,
	} {
		if got, err := Split(in, windows); err == nil {
			t.Errorf("%q がエラーにならない: %q", in, got)
		}
	}
}

func TestParsePolicy(t *testing.T) {
	if p, err := Declare("", nil, false); p != nil || err != nil {
		t.Fatalf("何も指定しなければ nil: %v %v", p, err)
	}
	for _, c := range []struct {
		allow string
		cmds  []string
	}{
		{"run,delete", nil},      // 知らない名前
		{"none,run", nil},        // none とほかの名前
		{"none,none", nil},       // none を 2 回
		{"get", []string{"git"}}, // --allow-cmd なのに run を許さない
		{"", []string{" "}},      // 空のコマンド
		{"", []string{"a|b"}},    // シェルの記号
	} {
		if _, err := Declare(c.allow, c.cmds, false); err == nil {
			t.Errorf("%q %q がエラーにならない", c.allow, c.cmds)
		}
	}
	for _, c := range []struct {
		allow string
		cmds  []string
	}{
		{"run,run", nil},     // 同じ名前を 2 回
		{"", []string{"''"}}, // 空の語 1 つ
	} {
		if _, err := Declare(c.allow, c.cmds, false); err != nil {
			t.Errorf("%q %q がエラーになる: %v", c.allow, c.cmds, err)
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
		p, err := Declare(c.allow, c.cmds, false)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := json.Marshal(p.Grant())
		if string(b) != c.want {
			t.Errorf("%q %q: %s（期待 %s）", c.allow, c.cmds, b, c.want)
		}
		var back Grant
		_ = json.Unmarshal(b, &back)
		if back.Describe() != p.Grant().Describe() {
			t.Errorf("届いた後の表示が違う: %q と %q", back.Describe(), p.Grant().Describe())
		}
	}
}

func TestPolicyCommand(t *testing.T) {
	p, err := Declare("", []string{"git status", "git log", "make"}, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, in := range []string{"git status", "git log -1 --oneline", "make", "make test"} {
		if _, err := p.Command(in); err != nil {
			t.Errorf("%q が許されない: %v", in, err)
		}
	}
	for _, in := range []string{
		"git push", "git", "git -C /tmp log", "/tmp/make", "./make", "gitx status", "sh -c make",
		"git log; rm -rf /", "make | sh", "",
	} {
		if _, err := p.Command(in); err == nil {
			t.Errorf("%q が許される", in)
		}
	}
}

// AC-0003-12-COMMAND: Windows では、コマンド名の大文字・小文字と .exe を区別しない。
func TestAC_0003_12_Command(t *testing.T) {
	p, err := Declare("", []string{"git"}, true)
	if err != nil {
		t.Fatal(err)
	}
	words, okErr := p.Command("Git.EXE status")
	_, ngErr := p.Command("git2 status")
	t.Logf("実際: Git.EXE status=%q（誤り %v）、git2 status の誤り=%v", words, okErr, ngErr)
	if okErr != nil || !slices.Equal(words, []string{"Git.EXE", "status"}) {
		t.Errorf("Git.EXE status が通らない: %q %v", words, okErr)
	}
	if ngErr == nil {
		t.Error("git2 status が断られない")
	}
}

// Windows では \ をそのままの文字にする（INV-0205）。それ以外では、\ と改行は改行の文字になる。
func TestSplitBackslash(t *testing.T) {
	for _, c := range []struct {
		in      string
		windows bool
		want    []string
	}{
		{`C:\bin\git.exe status`, true, []string{`C:\bin\git.exe`, "status"}},
		{`dir C:\`, true, []string{"dir", `C:\`}},
		{"echo a\\\nb", false, []string{"echo", "a\nb"}},
	} {
		got, err := Split(c.in, c.windows)
		if err != nil || !slices.Equal(got, c.want) {
			t.Errorf("%q（Windows %v）: %q %v（期待 %q）", c.in, c.windows, got, err, c.want)
		}
	}
	if got, err := Split(`echo "\$x"`, true); err == nil {
		t.Errorf("Windows で \"\\$x\" が許される: %q", got)
	}
}

// 空白だけの --allow も、付けていないのと同じ（INV-0201）。
func TestBlankAllow(t *testing.T) {
	p, err := Declare("  ", nil, false)
	if err != nil || p.Grant() != nil {
		t.Errorf("空白だけの --allow で限られる: %v", err)
	}
}
