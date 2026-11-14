//go:build windows

package mobilerelay

import (
	"os/exec"
	"syscall"
)

// hideWindow is execFile's windowsHide.
func hideWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
}
