package board

import (
	"os/exec"
	"syscall"
)

// hideWindow: a CLI run from the app opens no console window.
func hideWindow(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true} }
