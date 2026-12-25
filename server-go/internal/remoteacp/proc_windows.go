//go:build windows

package remoteacp

import (
	"context"
	"fmt"
	"os/exec"
	"strconv"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
)

const createNoWindow = 0x08000000

func platformSysProcAttr() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: createNoWindow,
	}
}

func killProcessTree(cmd *exec.Cmd, done <-chan struct{}) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	pid := cmd.Process.Pid
	if pid > 0 {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		tk := exec.CommandContext(ctx, "taskkill", "/F", "/T", "/PID", strconv.Itoa(pid))
		tk.SysProcAttr = platformSysProcAttr()
		_ = tk.Run()
		cancel()
	}
	if done != nil {
		select {
		case <-done:
			return
		default:
		}
	}
	_ = cmd.Process.Kill()
}

func platformOSLabel() string {
	ver := windows.RtlGetVersion()
	if ver != nil && ver.MajorVersion > 0 {
		return fmt.Sprintf("Windows %d.%d.%d", ver.MajorVersion, ver.MinorVersion, ver.BuildNumber)
	}
	return "Windows"
}
