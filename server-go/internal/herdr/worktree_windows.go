//go:build windows

package herdr

import (
	"os/exec"
	"syscall"
)

// worktreeProcAttr is execFile's windowsHide.
func worktreeProcAttr(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
}
