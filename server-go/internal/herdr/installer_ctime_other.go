//go:build !darwin && !linux

package herdr

import (
	"os"
	"time"
)

// fileCtime is fs.Stats ctime; the write time stands in where Go has no ctime.
func fileCtime(st os.FileInfo) time.Time { return st.ModTime() }
