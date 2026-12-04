//go:build !windows && !js

package app

import (
	"syscall"
	"time"
)

// perfRusage is the process's CPU time so far (user + system) and its peak
// resident size in the platform's getrusage unit (bytes on macOS).
func perfRusage() (time.Duration, int64) {
	var ru syscall.Rusage
	syscall.Getrusage(syscall.RUSAGE_SELF, &ru)
	return time.Duration(ru.Utime.Nano() + ru.Stime.Nano()), int64(ru.Maxrss)
}
