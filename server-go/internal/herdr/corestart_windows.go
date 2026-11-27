//go:build windows

package herdr

import (
	"os/exec"
	"syscall"
)

// procAttr: windowsHide.
func procAttr(cmd *exec.Cmd, _ bool) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
}
