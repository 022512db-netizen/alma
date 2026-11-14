//go:build windows

package acp

import (
	"io/fs"
	"os"
	"syscall"
)

func sysProcAttr() *syscall.SysProcAttr { return &syscall.SysProcAttr{HideWindow: true} }

// terminate is ChildProcess.kill() on Windows: TerminateProcess.
func terminate(p *os.Process) error { return p.Kill() }

func isExecutable(fs.FileInfo) bool { return true }
