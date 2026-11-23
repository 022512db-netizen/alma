//go:build windows

package app

import (
	"syscall"
	"time"
)

// perfRusage is the process's CPU time so far (user + system); Windows has
// no getrusage, so no peak resident size (0).
func perfRusage() (time.Duration, int64) {
	var c, e, k, u syscall.Filetime
	h, _ := syscall.GetCurrentProcess()
	if syscall.GetProcessTimes(h, &c, &e, &k, &u) != nil {
		return 0, 0
	}
	// Filetimes count 100 ns ticks.
	ticks := func(f syscall.Filetime) int64 { return int64(f.HighDateTime)<<32 | int64(f.LowDateTime) }
	return time.Duration(ticks(k)+ticks(u)) * 100, 0
}
