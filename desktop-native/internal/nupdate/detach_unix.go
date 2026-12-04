//go:build !windows && !js

package nupdate

import (
	"os/exec"
	"syscall"
)

// detach starts the helper in a session of its own, so it outlives the app.
func detach(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
}

func hideConsole(*exec.Cmd) {}
