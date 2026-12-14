//go:build !windows

package mcpclient

import (
	"os"
	"os/exec"
	"syscall"
)

// hideWindow puts each stdio MCP server into its own session (and process
// group) on Unix so a server or its subprocess calling kill(0, SIGTERM) can
// never signal alma-server's process group (X: @shenggxhz).
func hideWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
}

// terminate signals the MCP server's own process group (guarded against
// signalling pid <= 1 or Alma's own process group), falling back to the
// process itself.
func terminate(p *os.Process) {
	if p == nil {
		return
	}
	if p.Pid > 1 && p.Pid != syscall.Getpgrp() {
		if syscall.Kill(-p.Pid, syscall.SIGTERM) == nil {
			return
		}
	}
	_ = p.Signal(syscall.SIGTERM)
}

func forceKill(p *os.Process) {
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
