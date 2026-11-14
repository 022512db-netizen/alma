//go:build unix

package nodechild

import (
	"os/exec"
	"syscall"
	"time"
)

// setProcAttr puts the child in its own session, and so its own process
// group, so stopping it also stops what it spawned (agent shells, MCP
// servers). A session and not just a group: a group of its own under our
// controlling terminal is a background job there, and the kernel stops it
// (SIGTTOU/SIGTTIN) the first time it touches the terminal — alma-server
// started from a shell then never came up, its Node child in state T. A new
// session has no controlling terminal, so nothing stops it. (Setsid makes the
// child a group leader; Setpgid on top would fail with EPERM.)
func setProcAttr(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.Setsid = true
	setPdeathsig(cmd.SysProcAttr)
}

// stopProcess sends SIGTERM to the child's group and SIGKILL after timeout.
func stopProcess(cmd *exec.Cmd, timeout time.Duration, exited <-chan error) {
	pid := cmd.Process.Pid
	_ = syscall.Kill(-pid, syscall.SIGTERM)
	select {
	case <-exited:
		// The leader is gone; anything left in its group goes too.
		_ = syscall.Kill(-pid, syscall.SIGKILL)
	case <-time.After(timeout):
		_ = syscall.Kill(-pid, syscall.SIGKILL)
		<-exited
	}
}
