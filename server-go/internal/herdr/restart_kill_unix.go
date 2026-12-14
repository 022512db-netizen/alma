//go:build !windows

package herdr

import (
	"errors"
	"syscall"
)

// killProcessGroup is process.kill(-group, sig), guarded so a bogus group
// (<= 1, which would hit Alma's own group or every process) or Alma's own
// process group is never signalled (X: @shenggxhz).
func killProcessGroup(group int, sig string) error {
	if group <= 1 || group == syscall.Getpgrp() {
		return errors.New("refusing to signal invalid or own process group")
	}
	s := syscall.SIGTERM
	if sig == "SIGKILL" {
		s = syscall.SIGKILL
	}
	return syscall.Kill(-group, s)
}
