//go:build unix

package linuxscreen

import (
	"os"
	"syscall"
)

// fileOwner is a file's owner; false when it can't be read.
func fileOwner(p string) (int, bool) {
	st, err := os.Stat(p)
	if err != nil {
		return 0, false
	}
	sys, ok := st.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, false
	}
	return int(sys.Uid), true
}
