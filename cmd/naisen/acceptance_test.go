//go:build linux

package main

import (
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// 受入基準（spec/features）のテスト。受入基準 1 件につき関数が 1 つあり、中身は test/acceptance の Python のスクリプトにある。
// 次の受入基準は、部品の Go のテストで確かめるので、ここには無い:
// AC-0001-13、AC-0003-12、AC-0004-18〜21、AC-0005-12・18〜21

// beforeCommit は、並べ替える前のコミット。この版の naisen ともつながることと、gui のページが変わらないことを確かめる。
const beforeCommit = "7c1cc4a"

const repoRoot = "../.."

// errMissing は、この環境では用意できないもの（テストを失敗にせず、省く）。
type errMissing struct{ reason string }

func (e errMissing) Error() string { return e.reason }

// fixture は、テストに渡すもの（ビルドした naisen など）。使うテストが最初に来たときに 1 回だけ作り、場所を環境変数 env で渡す。
// 環境変数が先に決まっていれば、作らずにそれを使う（別の naisen に差し替えて確かめるため）。
type fixture struct {
	env  string
	make func(dir string) (string, error)

	once sync.Once
	path string
	err  error
}

func (f *fixture) get() (string, error) {
	f.once.Do(func() {
		if f.path = os.Getenv(f.env); f.path != "" {
			return
		}
		dir, err := workDir()
		if err != nil {
			f.err = err
			return
		}
		f.path, f.err = f.make(dir)
	})
	return f.path, f.err
}

var (
	current = &fixture{env: "NAISEN_BIN", make: func(dir string) (string, error) {
		return goBuild(repoRoot, filepath.Join(dir, "naisen"), "")
	}}
	before = &fixture{env: "NAISEN_BIN_7C1CC4A", make: func(dir string) (string, error) {
		src, err := beforeSource()
		if err != nil {
			return "", err
		}
		return goBuild(src, filepath.Join(dir, "naisen-"+beforeCommit), "")
	}}
	beforeGUI = &fixture{env: "NAISEN_GUI_7C1CC4A", make: func(string) (string, error) {
		src, err := beforeSource()
		return filepath.Join(src, "cmd/naisen/gui.html"), err
	}}
	v122 = versioned("v1.2.2")
	v123 = versioned("v1.2.3")
	v124 = versioned("v1.2.4")
	v129 = versioned("v1.2.9")
	dist = &fixture{env: "NAISEN_DIST_V9_9_9", make: buildRelease}
)

// versioned は、版 v を埋め込んだ naisen。
func versioned(v string) *fixture {
	env := "NAISEN_BIN_" + strings.ToUpper(strings.ReplaceAll(v, ".", "_"))
	return &fixture{env: env, make: func(dir string) (string, error) {
		return goBuild(repoRoot, filepath.Join(dir, "naisen-"+v), v)
	}}
}

// workDir は、ビルドしたものとスクリプトの作業場所を置くところ。TestMain が最後に消す。
// ソケットのパスの長さには上限があるので、名前の長い t.TempDir は使わない。
var workDir = sync.OnceValues(func() (string, error) { return os.MkdirTemp("", "naisen-ac") })

func TestMain(m *testing.M) {
	code := m.Run()
	if dir, err := workDir(); err == nil {
		os.RemoveAll(dir)
	}
	os.Exit(code)
}

func command(dir, name string, args ...string) error {
	c := exec.Command(name, args...)
	c.Dir = dir
	if out, err := c.CombinedOutput(); err != nil {
		return errors.New(name + " " + strings.Join(args, " ") + ": " + err.Error() + "\n" + string(out))
	}
	return nil
}

// goBuild は、src の naisen を out に作る。version が空なら、版を埋め込まない（naisen version は (devel)）。
func goBuild(src, out, version string) (string, error) {
	args := []string{"build", "-buildvcs=false", "-o", out}
	if version != "" {
		args = append(args, "-ldflags", "-X main.version="+version)
	}
	return out, command(src, "go", append(args, "./cmd/naisen")...)
}

// beforeSource は、並べ替える前のコミットのファイルを取り出す。
var beforeSource = sync.OnceValues(func() (string, error) {
	if err := command(repoRoot, "git", "cat-file", "-e", beforeCommit+"^{commit}"); err != nil {
		return "", errMissing{"コミット " + beforeCommit + " が無い（浅い clone なら git fetch --unshallow で取れる）: " + err.Error()}
	}
	dir, err := workDir()
	if err != nil {
		return "", err
	}
	src := filepath.Join(dir, "src-"+beforeCommit)
	if err := os.Mkdir(src, 0o755); err != nil {
		return "", err
	}
	return src, command(repoRoot, "sh", "-c", `git archive "$1" | tar -x -C "$2"`, "sh", beforeCommit, src)
})

// buildRelease は、scripts/build-release.sh v9.9.9 の結果を返す。リポジトリの dist を消さないように、写しで動かす。
func buildRelease(dir string) (string, error) {
	src := filepath.Join(dir, "src-release")
	for _, d := range []string{"cmd", "internal", "scripts"} {
		if err := os.CopyFS(filepath.Join(src, d), os.DirFS(filepath.Join(repoRoot, d))); err != nil {
			return "", err
		}
	}
	for _, f := range []string{"go.mod", "go.sum", "README.md"} {
		b, err := os.ReadFile(filepath.Join(repoRoot, f))
		if err != nil {
			return "", err
		}
		if err := os.WriteFile(filepath.Join(src, f), b, 0o644); err != nil {
			return "", err
		}
	}
	return filepath.Join(src, "dist"), command(src, "scripts/build-release.sh", "v9.9.9")
}

// usable は、スクリプトを動かせる環境かを確かめる。
var usable = sync.OnceValue(func() error {
	for _, name := range []string{"python3", "unshare", "mount"} {
		if _, err := exec.LookPath(name); err != nil {
			return errMissing{name + " が無い"}
		}
	}
	// run.py と同じ手順（名前空間を作ってマウントし、その中で元の利用者に戻る）が通るか
	user, group := "--map-user="+strconv.Itoa(os.Getuid()), "--map-group="+strconv.Itoa(os.Getgid())
	err := command(".", "unshare", "-rnm", "sh", "-c", `mount -t tmpfs tmpfs /run && exec unshare -U "$@" true`, "sh", user, group)
	if err != nil {
		return errMissing{"名前空間を作れない（Ubuntu なら sudo sysctl -w kernel.apparmor_restrict_unprivileged_userns=0）: " + err.Error()}
	}
	// スクリプトと、スクリプトが読む文書を読んでおく。変わったときに、go test が前の結果（cached）を使わないようにするため
	for _, root := range []string{"test/acceptance", "README.md", "skills/naisen/SKILL.md"} {
		err := filepath.WalkDir(filepath.Join(repoRoot, root), func(path string, d fs.DirEntry, err error) error {
			if err == nil && !d.IsDir() {
				_, err = os.ReadFile(path)
			}
			return err
		})
		if err != nil {
			return err
		}
	}
	return nil
})

// acceptance は、受入基準 id のスクリプトを動かす。スクリプトが出した実際の値を t.Log で残し、終了コードで判定する。
// 確かめる naisen のほかに使うものは、fixtures で渡す。
func acceptance(t *testing.T, id string, fixtures ...*fixture) {
	t.Helper()
	t.Parallel()
	check := func(err error) {
		t.Helper()
		var missing errMissing
		if errors.As(err, &missing) {
			t.Skip("省略: " + missing.reason)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	check(usable())
	dir, err := workDir()
	check(err)
	c := exec.Command("python3", filepath.Join(repoRoot, "test/acceptance/run.py"), id)
	c.Env = append(os.Environ(), "NAISEN_AC_DIR="+filepath.Join(dir, "w"))
	for _, f := range append(fixtures, current) {
		path, err := f.get()
		check(err)
		c.Env = append(c.Env, f.env+"="+path)
	}
	out, err := c.CombinedOutput()
	var rest []string
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if strings.HasPrefix(line, "実際: ") {
			t.Log(line)
		} else {
			rest = append(rest, line)
		}
	}
	const skipped = 77 // run.py の終了コード（この環境では確かめられない）
	if c.ProcessState != nil && c.ProcessState.ExitCode() == skipped {
		t.Skip(strings.Join(rest, "\n"))
	}
	if err != nil {
		t.Errorf("%v\n%s", err, strings.Join(rest, "\n"))
	}
}

// FEAT-0001-CALL 通話を始める・終える

func TestAC_0001_01_Number(t *testing.T)    { acceptance(t, "AC-0001-01") }
func TestAC_0001_02_Number(t *testing.T)    { acceptance(t, "AC-0001-02") }
func TestAC_0001_03_Number(t *testing.T)    { acceptance(t, "AC-0001-03") }
func TestAC_0001_04_Number(t *testing.T)    { acceptance(t, "AC-0001-04") }
func TestAC_0001_05_Number(t *testing.T)    { acceptance(t, "AC-0001-05") }
func TestAC_0001_06_Bind(t *testing.T)      { acceptance(t, "AC-0001-06") }
func TestAC_0001_07_Bind(t *testing.T)      { acceptance(t, "AC-0001-07") }
func TestAC_0001_08_Bind(t *testing.T)      { acceptance(t, "AC-0001-08") }
func TestAC_0001_09_Bind(t *testing.T)      { acceptance(t, "AC-0001-09") }
func TestAC_0001_10_Confirm(t *testing.T)   { acceptance(t, "AC-0001-10") }
func TestAC_0001_11_Confirm(t *testing.T)   { acceptance(t, "AC-0001-11") }
func TestAC_0001_12_Confirm(t *testing.T)   { acceptance(t, "AC-0001-12") }
func TestAC_0001_14_Answer(t *testing.T)    { acceptance(t, "AC-0001-14") }
func TestAC_0001_15_Answer(t *testing.T)    { acceptance(t, "AC-0001-15") }
func TestAC_0001_16_Answer(t *testing.T)    { acceptance(t, "AC-0001-16") }
func TestAC_0001_17_Answer(t *testing.T)    { acceptance(t, "AC-0001-17") }
func TestAC_0001_18_Answer(t *testing.T)    { acceptance(t, "AC-0001-18") }
func TestAC_0001_19_Answer(t *testing.T)    { acceptance(t, "AC-0001-19") }
func TestAC_0001_20_Auto(t *testing.T)      { acceptance(t, "AC-0001-20") }
func TestAC_0001_21_Busy(t *testing.T)      { acceptance(t, "AC-0001-21") }
func TestAC_0001_22_Busy(t *testing.T)      { acceptance(t, "AC-0001-22") }
func TestAC_0001_23_Busy(t *testing.T)      { acceptance(t, "AC-0001-23") }
func TestAC_0001_24_Version(t *testing.T)   { acceptance(t, "AC-0001-24") }
func TestAC_0001_25_Version(t *testing.T)   { acceptance(t, "AC-0001-25") }
func TestAC_0001_26_Host(t *testing.T)      { acceptance(t, "AC-0001-26") }
func TestAC_0001_27_Host(t *testing.T)      { acceptance(t, "AC-0001-27") }
func TestAC_0001_28_Host(t *testing.T)      { acceptance(t, "AC-0001-28") }
func TestAC_0001_29_Host(t *testing.T)      { acceptance(t, "AC-0001-29") }
func TestAC_0001_30_Pick(t *testing.T)      { acceptance(t, "AC-0001-30") }
func TestAC_0001_31_Pick(t *testing.T)      { acceptance(t, "AC-0001-31") }
func TestAC_0001_32_Pick(t *testing.T)      { acceptance(t, "AC-0001-32") }
func TestAC_0001_33_Pick(t *testing.T)      { acceptance(t, "AC-0001-33") }
func TestAC_0001_34_Pick(t *testing.T)      { acceptance(t, "AC-0001-34") }
func TestAC_0001_35_End(t *testing.T)       { acceptance(t, "AC-0001-35") }
func TestAC_0001_36_End(t *testing.T)       { acceptance(t, "AC-0001-36") }
func TestAC_0001_37_End(t *testing.T)       { acceptance(t, "AC-0001-37") }
func TestAC_0001_38_Interrupt(t *testing.T) { acceptance(t, "AC-0001-38") }
func TestAC_0001_39_Interrupt(t *testing.T) { acceptance(t, "AC-0001-39") }
func TestAC_0001_40_Interrupt(t *testing.T) { acceptance(t, "AC-0001-40") }
func TestAC_0001_41_Unknown(t *testing.T)   { acceptance(t, "AC-0001-41") }
func TestAC_0001_42_Unknown(t *testing.T)   { acceptance(t, "AC-0001-42") }
func TestAC_0001_43_Caller(t *testing.T)    { acceptance(t, "AC-0001-43") }
func TestAC_0001_44_Screen(t *testing.T)    { acceptance(t, "AC-0001-44") }
func TestAC_0001_45_Screen(t *testing.T)    { acceptance(t, "AC-0001-45") }
func TestAC_0001_46_Screen(t *testing.T)    { acceptance(t, "AC-0001-46") }
func TestAC_0001_47_Waiting(t *testing.T)   { acceptance(t, "AC-0001-47") }

// FEAT-0002-DIRECTORY 電話帳で内線を探す

func TestAC_0002_01_Probe(t *testing.T) { acceptance(t, "AC-0002-01") }
func TestAC_0002_02_Probe(t *testing.T) { acceptance(t, "AC-0002-02") }
func TestAC_0002_03_Probe(t *testing.T) { acceptance(t, "AC-0002-03") }
func TestAC_0002_04_Probe(t *testing.T) { acceptance(t, "AC-0002-04") }
func TestAC_0002_05_Probe(t *testing.T) { acceptance(t, "AC-0002-05") }
func TestAC_0002_06_List(t *testing.T)  { acceptance(t, "AC-0002-06") }
func TestAC_0002_07_List(t *testing.T)  { acceptance(t, "AC-0002-07") }
func TestAC_0002_08_List(t *testing.T)  { acceptance(t, "AC-0002-08") }
func TestAC_0002_09_List(t *testing.T)  { acceptance(t, "AC-0002-09") }
func TestAC_0002_10_List(t *testing.T)  { acceptance(t, "AC-0002-10") }
func TestAC_0002_11_Merge(t *testing.T) { acceptance(t, "AC-0002-11") }
func TestAC_0002_12_Merge(t *testing.T) { acceptance(t, "AC-0002-12") }
func TestAC_0002_13_Merge(t *testing.T) { acceptance(t, "AC-0002-13") }

// FEAT-0003-LIMIT 相手にできることを限る

func TestAC_0003_01_Default(t *testing.T) { acceptance(t, "AC-0003-01") }
func TestAC_0003_02_Kind(t *testing.T)    { acceptance(t, "AC-0003-02") }
func TestAC_0003_03_Kind(t *testing.T)    { acceptance(t, "AC-0003-03") }
func TestAC_0003_04_Kind(t *testing.T)    { acceptance(t, "AC-0003-04") }
func TestAC_0003_05_Kind(t *testing.T)    { acceptance(t, "AC-0003-05") }
func TestAC_0003_06_Ls(t *testing.T)      { acceptance(t, "AC-0003-06") }
func TestAC_0003_07_Command(t *testing.T) { acceptance(t, "AC-0003-07") }
func TestAC_0003_08_Command(t *testing.T) { acceptance(t, "AC-0003-08") }
func TestAC_0003_09_Command(t *testing.T) { acceptance(t, "AC-0003-09") }
func TestAC_0003_10_Command(t *testing.T) { acceptance(t, "AC-0003-10") }
func TestAC_0003_11_Command(t *testing.T) { acceptance(t, "AC-0003-11") }
func TestAC_0003_13_Command(t *testing.T) { acceptance(t, "AC-0003-13") }
func TestAC_0003_14_Command(t *testing.T) { acceptance(t, "AC-0003-14") }
func TestAC_0003_15_Startup(t *testing.T) { acceptance(t, "AC-0003-15") }
func TestAC_0003_16_Show(t *testing.T)    { acceptance(t, "AC-0003-16") }
func TestAC_0003_17_Show(t *testing.T)    { acceptance(t, "AC-0003-17") }
func TestAC_0003_18_Show(t *testing.T)    { acceptance(t, "AC-0003-18") }
func TestAC_0003_19_Show(t *testing.T)    { acceptance(t, "AC-0003-19") }
func TestAC_0003_20_Show(t *testing.T)    { acceptance(t, "AC-0003-20") }
func TestAC_0003_21_Show(t *testing.T)    { acceptance(t, "AC-0003-21") }
func TestAC_0003_22_Show(t *testing.T)    { acceptance(t, "AC-0003-22") }

// FEAT-0004-RUN 相手側でコマンドを実行する

func TestAC_0004_01_Exit(t *testing.T)   { acceptance(t, "AC-0004-01") }
func TestAC_0004_02_Exit(t *testing.T)   { acceptance(t, "AC-0004-02") }
func TestAC_0004_03_Exit(t *testing.T)   { acceptance(t, "AC-0004-03") }
func TestAC_0004_04_Exit(t *testing.T)   { acceptance(t, "AC-0004-04") }
func TestAC_0004_05_Exit(t *testing.T)   { acceptance(t, "AC-0004-05") }
func TestAC_0004_06_Exit(t *testing.T)   { acceptance(t, "AC-0004-06") }
func TestAC_0004_07_Exit(t *testing.T)   { acceptance(t, "AC-0004-07") }
func TestAC_0004_08_Exit(t *testing.T)   { acceptance(t, "AC-0004-08") }
func TestAC_0004_09_Cancel(t *testing.T) { acceptance(t, "AC-0004-09") }
func TestAC_0004_10_Cancel(t *testing.T) { acceptance(t, "AC-0004-10") }
func TestAC_0004_11_Cancel(t *testing.T) { acceptance(t, "AC-0004-11") }
func TestAC_0004_12_Cancel(t *testing.T) { acceptance(t, "AC-0004-12") }
func TestAC_0004_13_Drain(t *testing.T)  { acceptance(t, "AC-0004-13") }
func TestAC_0004_14_Drain(t *testing.T)  { acceptance(t, "AC-0004-14") }
func TestAC_0004_15_Drain(t *testing.T)  { acceptance(t, "AC-0004-15") }
func TestAC_0004_16_Output(t *testing.T) { acceptance(t, "AC-0004-16") }
func TestAC_0004_17_Output(t *testing.T) { acceptance(t, "AC-0004-17") }
func TestAC_0004_22_Stdin(t *testing.T)  { acceptance(t, "AC-0004-22") }
func TestAC_0004_23_Stdin(t *testing.T)  { acceptance(t, "AC-0004-23") }
func TestAC_0004_24_Stdin(t *testing.T)  { acceptance(t, "AC-0004-24") }
func TestAC_0004_25_Stdin(t *testing.T)  { acceptance(t, "AC-0004-25") }
func TestAC_0004_26_Shell(t *testing.T)  { acceptance(t, "AC-0004-26") }
func TestAC_0004_27_Shell(t *testing.T)  { acceptance(t, "AC-0004-27") }
func TestAC_0004_28_Shell(t *testing.T)  { acceptance(t, "AC-0004-28") }
func TestAC_0004_29_Notice(t *testing.T) { acceptance(t, "AC-0004-29") }
func TestAC_0004_30_Direct(t *testing.T) { acceptance(t, "AC-0004-30") }
func TestAC_0004_31_Direct(t *testing.T) { acceptance(t, "AC-0004-31") }
func TestAC_0004_32_Direct(t *testing.T) { acceptance(t, "AC-0004-32") }
func TestAC_0004_33_Direct(t *testing.T) { acceptance(t, "AC-0004-33") }

// FEAT-0005-FILES ファイルとディレクトリをやり取りする

func TestAC_0005_01_Place(t *testing.T)     { acceptance(t, "AC-0005-01") }
func TestAC_0005_02_Place(t *testing.T)     { acceptance(t, "AC-0005-02") }
func TestAC_0005_03_Place(t *testing.T)     { acceptance(t, "AC-0005-03") }
func TestAC_0005_04_Place(t *testing.T)     { acceptance(t, "AC-0005-04") }
func TestAC_0005_05_Place(t *testing.T)     { acceptance(t, "AC-0005-05") }
func TestAC_0005_06_Same(t *testing.T)      { acceptance(t, "AC-0005-06") }
func TestAC_0005_07_Same(t *testing.T)      { acceptance(t, "AC-0005-07") }
func TestAC_0005_08_Same(t *testing.T)      { acceptance(t, "AC-0005-08") }
func TestAC_0005_09_Same(t *testing.T)      { acceptance(t, "AC-0005-09") }
func TestAC_0005_10_Same(t *testing.T)      { acceptance(t, "AC-0005-10") }
func TestAC_0005_11_Same(t *testing.T)      { acceptance(t, "AC-0005-11") }
func TestAC_0005_13_Overwrite(t *testing.T) { acceptance(t, "AC-0005-13") }
func TestAC_0005_14_Overwrite(t *testing.T) { acceptance(t, "AC-0005-14") }
func TestAC_0005_15_Overwrite(t *testing.T) { acceptance(t, "AC-0005-15") }
func TestAC_0005_16_Overwrite(t *testing.T) { acceptance(t, "AC-0005-16") }
func TestAC_0005_17_Overwrite(t *testing.T) { acceptance(t, "AC-0005-17") }
func TestAC_0005_22_Source(t *testing.T)    { acceptance(t, "AC-0005-22") }
func TestAC_0005_23_Source(t *testing.T)    { acceptance(t, "AC-0005-23") }
func TestAC_0005_24_Cancel(t *testing.T)    { acceptance(t, "AC-0005-24") }
func TestAC_0005_25_Cancel(t *testing.T)    { acceptance(t, "AC-0005-25") }
func TestAC_0005_26_Cancel(t *testing.T)    { acceptance(t, "AC-0005-26") }
func TestAC_0005_27_List(t *testing.T)      { acceptance(t, "AC-0005-27") }
func TestAC_0005_28_List(t *testing.T)      { acceptance(t, "AC-0005-28") }
func TestAC_0005_29_List(t *testing.T)      { acceptance(t, "AC-0005-29") }
func TestAC_0005_30_List(t *testing.T)      { acceptance(t, "AC-0005-30") }
func TestAC_0005_31_Notice(t *testing.T)    { acceptance(t, "AC-0005-31") }
func TestAC_0005_32_Refuse(t *testing.T)    { acceptance(t, "AC-0005-32") }

// FEAT-0006-FORWARD TCP を転送する

func TestAC_0006_01_Relay(t *testing.T) { acceptance(t, "AC-0006-01") }
func TestAC_0006_02_Relay(t *testing.T) { acceptance(t, "AC-0006-02") }
func TestAC_0006_03_Relay(t *testing.T) { acceptance(t, "AC-0006-03") }
func TestAC_0006_04_Relay(t *testing.T) { acceptance(t, "AC-0006-04") }
func TestAC_0006_05_Bind(t *testing.T)  { acceptance(t, "AC-0006-05") }
func TestAC_0006_06_Bind(t *testing.T)  { acceptance(t, "AC-0006-06") }
func TestAC_0006_07_Bind(t *testing.T)  { acceptance(t, "AC-0006-07") }
func TestAC_0006_08_Bind(t *testing.T)  { acceptance(t, "AC-0006-08") }
func TestAC_0006_09_Bind(t *testing.T)  { acceptance(t, "AC-0006-09") }
func TestAC_0006_10_Fail(t *testing.T)  { acceptance(t, "AC-0006-10") }
func TestAC_0006_11_Fail(t *testing.T)  { acceptance(t, "AC-0006-11") }
func TestAC_0006_12_Fail(t *testing.T)  { acceptance(t, "AC-0006-12") }
func TestAC_0006_13_Start(t *testing.T) { acceptance(t, "AC-0006-13") }
func TestAC_0006_14_Start(t *testing.T) { acceptance(t, "AC-0006-14") }

// FEAT-0007-MULTIPLEX 1 つの通話で同時にいくつも頼む

func TestAC_0007_01_Independent(t *testing.T) { acceptance(t, "AC-0007-01") }
func TestAC_0007_02_Independent(t *testing.T) { acceptance(t, "AC-0007-02") }
func TestAC_0007_03_Independent(t *testing.T) { acceptance(t, "AC-0007-03") }
func TestAC_0007_04_Wire(t *testing.T)        { acceptance(t, "AC-0007-04", before) }
func TestAC_0007_05_Wire(t *testing.T)        { acceptance(t, "AC-0007-05", before) }
func TestAC_0007_06_Wire(t *testing.T)        { acceptance(t, "AC-0007-06") }
func TestAC_0007_07_Wire(t *testing.T)        { acceptance(t, "AC-0007-07") }
func TestAC_0007_08_Wire(t *testing.T)        { acceptance(t, "AC-0007-08") }
func TestAC_0007_09_Wire(t *testing.T)        { acceptance(t, "AC-0007-09") }
func TestAC_0007_10_Wire(t *testing.T)        { acceptance(t, "AC-0007-10") }
func TestAC_0007_11_Wire(t *testing.T)        { acceptance(t, "AC-0007-11") }
func TestAC_0007_12_Wire(t *testing.T)        { acceptance(t, "AC-0007-12") }
func TestAC_0007_13_Closed(t *testing.T)      { acceptance(t, "AC-0007-13") }
func TestAC_0007_14_Closed(t *testing.T)      { acceptance(t, "AC-0007-14") }

// FEAT-0008-COMMANDS 端末と別の端末から使う

func TestAC_0008_01_Choose(t *testing.T)  { acceptance(t, "AC-0008-01") }
func TestAC_0008_02_Choose(t *testing.T)  { acceptance(t, "AC-0008-02") }
func TestAC_0008_03_Choose(t *testing.T)  { acceptance(t, "AC-0008-03") }
func TestAC_0008_04_Socket(t *testing.T)  { acceptance(t, "AC-0008-04") }
func TestAC_0008_05_Socket(t *testing.T)  { acceptance(t, "AC-0008-05") }
func TestAC_0008_06_Socket(t *testing.T)  { acceptance(t, "AC-0008-06") }
func TestAC_0008_07_Socket(t *testing.T)  { acceptance(t, "AC-0008-07") }
func TestAC_0008_08_Status(t *testing.T)  { acceptance(t, "AC-0008-08") }
func TestAC_0008_09_Status(t *testing.T)  { acceptance(t, "AC-0008-09") }
func TestAC_0008_10_Status(t *testing.T)  { acceptance(t, "AC-0008-10") }
func TestAC_0008_11_Repl(t *testing.T)    { acceptance(t, "AC-0008-11") }
func TestAC_0008_12_Repl(t *testing.T)    { acceptance(t, "AC-0008-12") }
func TestAC_0008_13_Repl(t *testing.T)    { acceptance(t, "AC-0008-13") }
func TestAC_0008_14_Repl(t *testing.T)    { acceptance(t, "AC-0008-14") }
func TestAC_0008_15_Repl(t *testing.T)    { acceptance(t, "AC-0008-15") }
func TestAC_0008_16_Repl(t *testing.T)    { acceptance(t, "AC-0008-16") }
func TestAC_0008_17_Repl(t *testing.T)    { acceptance(t, "AC-0008-17") }
func TestAC_0008_18_Notty(t *testing.T)   { acceptance(t, "AC-0008-18") }
func TestAC_0008_19_Place(t *testing.T)   { acceptance(t, "AC-0008-19") }
func TestAC_0008_20_Place(t *testing.T)   { acceptance(t, "AC-0008-20") }
func TestAC_0008_21_Place(t *testing.T)   { acceptance(t, "AC-0008-21") }
func TestAC_0008_22_Docs(t *testing.T)    { acceptance(t, "AC-0008-22") }
func TestAC_0008_23_Codes(t *testing.T)   { acceptance(t, "AC-0008-23") }
func TestAC_0008_24_Codes(t *testing.T)   { acceptance(t, "AC-0008-24", v123) }
func TestAC_0008_25_Codes(t *testing.T)   { acceptance(t, "AC-0008-25") }
func TestAC_0008_26_Updated(t *testing.T) { acceptance(t, "AC-0008-26", v123, v124) }

// FEAT-0009-GUI ウィンドウでファイルをやり取りする

func TestAC_0009_01_Access(t *testing.T)   { acceptance(t, "AC-0009-01") }
func TestAC_0009_02_Access(t *testing.T)   { acceptance(t, "AC-0009-02") }
func TestAC_0009_03_Access(t *testing.T)   { acceptance(t, "AC-0009-03") }
func TestAC_0009_04_Access(t *testing.T)   { acceptance(t, "AC-0009-04") }
func TestAC_0009_05_Access(t *testing.T)   { acceptance(t, "AC-0009-05", beforeGUI) }
func TestAC_0009_06_Both(t *testing.T)     { acceptance(t, "AC-0009-06") }
func TestAC_0009_07_Both(t *testing.T)     { acceptance(t, "AC-0009-07") }
func TestAC_0009_08_Both(t *testing.T)     { acceptance(t, "AC-0009-08") }
func TestAC_0009_09_Both(t *testing.T)     { acceptance(t, "AC-0009-09") }
func TestAC_0009_10_Drop(t *testing.T)     { acceptance(t, "AC-0009-10") }
func TestAC_0009_11_Drop(t *testing.T)     { acceptance(t, "AC-0009-11") }
func TestAC_0009_12_Drop(t *testing.T)     { acceptance(t, "AC-0009-12") }
func TestAC_0009_13_Drop(t *testing.T)     { acceptance(t, "AC-0009-13") }
func TestAC_0009_14_Download(t *testing.T) { acceptance(t, "AC-0009-14") }
func TestAC_0009_15_Download(t *testing.T) { acceptance(t, "AC-0009-15") }
func TestAC_0009_16_Download(t *testing.T) { acceptance(t, "AC-0009-16") }
func TestAC_0009_17_Lifetime(t *testing.T) { acceptance(t, "AC-0009-17") }
func TestAC_0009_18_Lifetime(t *testing.T) { acceptance(t, "AC-0009-18") }
func TestAC_0009_19_Lifetime(t *testing.T) { acceptance(t, "AC-0009-19") }
func TestAC_0009_20_Lifetime(t *testing.T) { acceptance(t, "AC-0009-20") }
func TestAC_0009_21_Start(t *testing.T)    { acceptance(t, "AC-0009-21") }
func TestAC_0009_22_Start(t *testing.T)    { acceptance(t, "AC-0009-22") }
func TestAC_0009_23_Start(t *testing.T)    { acceptance(t, "AC-0009-23") }
func TestAC_0009_24_Start(t *testing.T)    { acceptance(t, "AC-0009-24") }
func TestAC_0009_25_Start(t *testing.T)    { acceptance(t, "AC-0009-25") }

// FEAT-0010-UPDATE naisen を更新する

func TestAC_0010_01_Check(t *testing.T)   { acceptance(t, "AC-0010-01", v122, v123, v124) }
func TestAC_0010_02_Check(t *testing.T)   { acceptance(t, "AC-0010-02", v123) }
func TestAC_0010_03_Check(t *testing.T)   { acceptance(t, "AC-0010-03", v123) }
func TestAC_0010_04_Check(t *testing.T)   { acceptance(t, "AC-0010-04", v129) }
func TestAC_0010_05_Replace(t *testing.T) { acceptance(t, "AC-0010-05", v123, v124) }
func TestAC_0010_06_Replace(t *testing.T) { acceptance(t, "AC-0010-06", v123, v124) }
func TestAC_0010_07_Replace(t *testing.T) { acceptance(t, "AC-0010-07", v123, v124) }
func TestAC_0010_08_Replace(t *testing.T) { acceptance(t, "AC-0010-08", v123, v124) }
func TestAC_0010_09_Version(t *testing.T) { acceptance(t, "AC-0010-09", v123) }
func TestAC_0010_10_Version(t *testing.T) { acceptance(t, "AC-0010-10", v122, v123) }
func TestAC_0010_11_Asset(t *testing.T)   { acceptance(t, "AC-0010-11", v123, dist) }
func TestAC_0010_12_Asset(t *testing.T)   { acceptance(t, "AC-0010-12", dist) }
