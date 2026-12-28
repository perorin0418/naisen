package infra

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
)

// StartGui は、番号 number の電話の naisen gui を別のプロセスで起動する（対話プロンプトはそのまま使える）。
func StartGui(number int, stderr io.Writer) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	cmd := exec.Command(exe, "gui", "--line", strconv.Itoa(number))
	cmd.Stderr = stderr
	detach(cmd)
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("naisen gui を起動できません: %v", err)
	}
	go func() { _ = cmd.Wait() }()
	return nil
}

// openWindow は url を Edge か Chrome のアプリモードのウィンドウで開く。なければ既定のブラウザーで開く。
func openWindow(u string) bool {
	app := []string{"--app=" + u, "--window-size=1280,760"}
	var browsers [][]string
	switch runtime.GOOS {
	case "windows":
		var cands []string
		for _, env := range []string{"ProgramFiles(x86)", "ProgramFiles", "LocalAppData"} {
			base := os.Getenv(env)
			if base == "" {
				continue
			}
			cands = append(cands,
				filepath.Join(base, `Microsoft\Edge\Application\msedge.exe`),
				filepath.Join(base, `Google\Chrome\Application\chrome.exe`))
		}
		for _, p := range cands {
			if _, err := os.Stat(p); err == nil {
				browsers = append(browsers, append([]string{p}, app...))
			}
		}
		browsers = append(browsers, []string{"rundll32", "url.dll,FileProtocolHandler", u})
	case "darwin":
		for _, name := range []string{"Microsoft Edge", "Google Chrome", "Chromium"} {
			if _, err := os.Stat("/Applications/" + name + ".app"); err == nil {
				browsers = append(browsers, append([]string{"open", "-na", name, "--args"}, app...))
			}
		}
		browsers = append(browsers, []string{"open", u})
	default:
		if os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == "" {
			return false
		}
		for _, name := range []string{"microsoft-edge", "google-chrome", "chromium", "chromium-browser"} {
			if p, err := exec.LookPath(name); err == nil {
				browsers = append(browsers, append([]string{p}, app...))
			}
		}
		browsers = append(browsers, []string{"xdg-open", u})
	}
	for _, b := range browsers {
		cmd := exec.Command(b[0], b[1:]...)
		if err := cmd.Start(); err == nil {
			go func() { _ = cmd.Wait() }()
			return true
		}
	}
	return false
}
