//go:build windows

package acpsession

import (
	"errors"
	"os"
	"os/exec"
	"runtime"
	"syscall"
)

const isWindows = true

var runtimeGOOS = runtime.GOOS

// osSignal: Windows has no signals or groups; a pid is killed outright.
func osSignal(pid int, _ Signal) error {
	if pid <= 0 {
		return errors.New("no process groups on windows")
	}
	p, err := os.FindProcess(pid)
	if err != nil {
		return err
	}
	return p.Kill()
}

func hideWindow(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true} }
