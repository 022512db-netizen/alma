//go:build !windows && !js

package sidecar

import (
	"os/exec"
	"syscall"
)

// fa6NoTerminal runs cmd in a session of its own, with no controlling
// terminal. An interactive shell (`-i`) started from an app launched in a
// terminal otherwise tries to take that terminal over, is stopped by
// SIGTTOU, and never exits.
func fa6NoTerminal(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.Setsid = true
}
