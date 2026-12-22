//go:build unix

package herdr

import (
	"syscall"
	"time"
)

func perfCPU() (own, kids time.Duration) {
	of := func(who int) time.Duration {
		var r syscall.Rusage
		_ = syscall.Getrusage(who, &r)
		return time.Duration(r.Utime.Nano() + r.Stime.Nano())
	}
	return of(syscall.RUSAGE_SELF), of(syscall.RUSAGE_CHILDREN)
}
