//go:build windows

package e2e

import (
	"os/exec"
	"strconv"
	"syscall"

	"golang.org/x/sys/windows"
)

// interruptible は、合図がテスト自身に届かないように、別のプロセスグループで起動する。
func interruptible(c *exec.Cmd) {
	c.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NEW_PROCESS_GROUP}
}

// interrupt は Ctrl-Break を送る（別のプロセスグループには Ctrl-C を送れない。Go はどちらも os.Interrupt として届ける）。
func interrupt(c *exec.Cmd) error {
	return windows.GenerateConsoleCtrlEvent(windows.CTRL_BREAK_EVENT, uint32(c.Process.Pid))
}

// kill は c を、子のプロセス（cmd から起動した naisen など）ごと止める。
func kill(c *exec.Cmd) {
	_ = exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(c.Process.Pid)).Run()
	_ = c.Process.Kill()
}
