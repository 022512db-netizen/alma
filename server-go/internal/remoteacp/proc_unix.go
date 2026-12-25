//go:build !windows

package remoteacp

import (
	"os/exec"
	"runtime"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

func platformSysProcAttr() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{Setpgid: true}
}

func killProcessTree(cmd *exec.Cmd, done <-chan struct{}) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	pid := cmd.Process.Pid
	if pid > 0 {
		_ = syscall.Kill(-pid, syscall.SIGTERM)
		if done != nil {
			select {
			case <-done:
				return
			case <-time.After(100 * time.Millisecond):
			}
		} else {
			time.Sleep(50 * time.Millisecond)
		}
		_ = syscall.Kill(-pid, syscall.SIGKILL)
	}
	_ = cmd.Process.Kill()
}

func platformOSLabel() string {
	var u unix.Utsname
	if err := unix.Uname(&u); err == nil {
		sysName := strings.TrimSpace(unix.ByteSliceToString(u.Sysname[:]))
		rel := strings.TrimSpace(unix.ByteSliceToString(u.Release[:]))
		if sysName != "" {
			return strings.TrimSpace(sysName + " " + rel)
		}
	}
	return runtime.GOOS
}
