//go:build windows

package mcpclient

import (
	"os"
	"os/exec"
	"syscall"
)

const createNoWindow = 0x08000000

// hideWindow is spawn's windowsHide (the SDK sets it under Electron).
func hideWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
}

// terminate is child.kill(): TerminateProcess on Windows.
func terminate(p *os.Process) { _ = p.Kill() }

func forceKill(p *os.Process) { _ = p.Kill() }
