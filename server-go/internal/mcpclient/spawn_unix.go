//go:build !windows

package mcpclient

import (
	"os"
	"os/exec"
	"syscall"
)

func hideWindow(*exec.Cmd) {}

// terminate is child.kill() (SIGTERM).
func terminate(p *os.Process) { _ = p.Signal(syscall.SIGTERM) }
