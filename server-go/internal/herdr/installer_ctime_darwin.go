package herdr

import (
	"os"
	"syscall"
	"time"
)

// fileCtime is fs.Stats ctime.
func fileCtime(st os.FileInfo) time.Time {
	if s, ok := st.Sys().(*syscall.Stat_t); ok {
		return time.Unix(s.Ctimespec.Unix())
	}
	return st.ModTime()
}
