//go:build !windows

package herdr

import (
	"os/exec"
	"syscall"
)

// procAttr: noTerminal runs in a session of its own (detached), and the
// timeout's SIGKILL reaches the whole session.
func procAttr(cmd *exec.Cmd, noTerminal bool) {
	if !noTerminal {
		return
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
}
