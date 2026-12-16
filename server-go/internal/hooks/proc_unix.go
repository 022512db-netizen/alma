//go:build !windows

package hooks

import (
	"os"
	"os/exec"
	"syscall"
)

// isolateHookProc puts each user hook shell in its own session so a hook
// signalling its process group (e.g. kill 0) cannot signal alma-server.
func hookShellCommand(command string, _ []string) *exec.Cmd {
	return exec.Command("sh", "-c", command)
}

func isolateHookProc(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
}

func terminateHookProc(p *os.Process) error {
	if p == nil {
		return nil
	}
	if p.Pid > 1 && p.Pid != syscall.Getpgrp() {
		if err := syscall.Kill(-p.Pid, syscall.SIGTERM); err == nil {
			return nil
		}
	}
	return p.Signal(syscall.SIGTERM)
}

func killHookProc(p *os.Process) {
	if p == nil {
		return
	}
	if p.Pid > 1 && p.Pid != syscall.Getpgrp() {
		if syscall.Kill(-p.Pid, syscall.SIGKILL) == nil {
			return
		}
	}
	_ = p.Kill()
}
