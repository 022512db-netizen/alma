//go:build !windows

package acpsession

import (
	"os/exec"
	"runtime"
	"syscall"
)

const isWindows = false

var runtimeGOOS = runtime.GOOS

func osSignal(pid int, sig Signal) error {
	s := syscall.SIGTERM
	if sig == SIGKILL {
		s = syscall.SIGKILL
	}
	return syscall.Kill(pid, s)
}

func osOwnPgid() int { return syscall.Getpgrp() }

func hideWindow(*exec.Cmd) {}

func listWindowsProcesses() []ProcessInfo { return nil }

func queryWindowsCmdLine(int) string { return "" }
