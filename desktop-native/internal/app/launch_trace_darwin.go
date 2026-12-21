package app

import (
	"os"
	"time"

	"golang.org/x/sys/unix"
)

// processStart is when the kernel started this process.
func processStart() (time.Time, bool) {
	kp, err := unix.SysctlKinfoProc("kern.proc.pid", os.Getpid())
	if err != nil {
		return time.Time{}, false
	}
	tv := kp.Proc.P_starttime
	return time.Unix(int64(tv.Sec), int64(tv.Usec)*1000), true
}
