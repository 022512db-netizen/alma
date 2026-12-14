//go:build !windows

package acp

import (
	"io/fs"
	"os"
	"syscall"
)

// sysProcAttr isolates each ACP agent in its own session (and process group)
// so an agent or any tool/MCP server it launches calling kill(0, SIGTERM) can
// never signal alma-server's process group (X: @shenggxhz).
func sysProcAttr() *syscall.SysProcAttr { return &syscall.SysProcAttr{Setsid: true} }

func terminate(p *os.Process) error { return p.Signal(syscall.SIGTERM) }

func isExecutable(st fs.FileInfo) bool { return st.Mode()&0o111 != 0 }
