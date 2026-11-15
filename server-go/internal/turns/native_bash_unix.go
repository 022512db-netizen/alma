//go:build !windows

package turns

import (
	"os"
	"syscall"

	"golang.org/x/sys/unix"
)

const bashNativeSupported = true

// The shell leads its own process group (spawn's detached), so a kill
// reaches what it started.
func bashSysProcAttr() *syscall.SysProcAttr { return &syscall.SysProcAttr{Setpgid: true} }

// bashKillTree is killProcessTree: the group, else the process.
func bashKillTree(p *os.Process, sig syscall.Signal) {
	if err := syscall.Kill(-p.Pid, sig); err != nil {
		_ = p.Signal(sig)
	}
}

// bashSignalName: Node's close signal ("SIGTERM"), "" for a normal exit.
func bashSignalName(ps *os.ProcessState) string {
	ws, ok := ps.Sys().(syscall.WaitStatus)
	if !ok || !ws.Signaled() {
		return ""
	}
	if n := unix.SignalName(ws.Signal()); n != "" {
		return n
	}
	return ws.Signal().String()
}
