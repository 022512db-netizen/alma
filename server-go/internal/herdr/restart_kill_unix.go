//go:build !windows

package herdr

import "syscall"

// killProcessGroup is process.kill(-group, sig).
func killProcessGroup(group int, sig string) error {
	s := syscall.SIGTERM
	if sig == "SIGKILL" {
		s = syscall.SIGKILL
	}
	return syscall.Kill(-group, s)
}
