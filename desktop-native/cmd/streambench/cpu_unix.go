//go:build !windows

package main

import (
	"syscall"
	"time"
)

// cpu is the process's user + system CPU time (getrusage).
func cpu() time.Duration {
	var ru syscall.Rusage
	_ = syscall.Getrusage(syscall.RUSAGE_SELF, &ru)
	return time.Duration(ru.Utime.Nano() + ru.Stime.Nano())
}
