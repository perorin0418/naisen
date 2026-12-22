//go:build !windows

package e2e

import (
	"os"
	"os/exec"
)

func interruptible(*exec.Cmd) {}

// interrupt は Ctrl-C にあたる合図を送る。
func interrupt(c *exec.Cmd) error { return c.Process.Signal(os.Interrupt) }
