//go:build windows

package tts

import (
	"os/exec"
	"syscall"
)

// prepCmd: windowsHide; a timeout kills the process (Node's SIGTERM is
// TerminateProcess there too).
func prepCmd(cmd *exec.Cmd, _ bool) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
}
