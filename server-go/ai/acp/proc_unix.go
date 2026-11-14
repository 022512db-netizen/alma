//go:build !windows

package acp

import (
	"io/fs"
	"os"
	"syscall"
)

func sysProcAttr() *syscall.SysProcAttr { return nil }

func terminate(p *os.Process) error { return p.Signal(syscall.SIGTERM) }

func isExecutable(st fs.FileInfo) bool { return st.Mode()&0o111 != 0 }
