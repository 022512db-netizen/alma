//go:build !windows

package herdr

import (
	"errors"
	"math"
	"os"
	"syscall"
)

// fileIno is the file's inode, for fileStamp.
func fileIno(st os.FileInfo) uint64 {
	if s, ok := st.Sys().(*syscall.Stat_t); ok {
		return uint64(s.Ino)
	}
	return 0
}

// SleepPidAlive is sleep.ts pidAlive: process.kill(pid, 0), where EPERM
// still means alive and a pid that isn't an int32 throws.
func SleepPidAlive(pid float64) bool {
	if pid != math.Trunc(pid) || pid < math.MinInt32 || pid > math.MaxInt32 {
		return false
	}
	err := syscall.Kill(int(pid), 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}
