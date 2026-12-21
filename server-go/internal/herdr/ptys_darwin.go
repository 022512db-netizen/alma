package herdr

import (
	"os"

	"golang.org/x/sys/unix"
)

// PtyUsage is how many pseudo-terminals the computer has in use and how
// many it can have at once. macOS allows kern.tty.ptmx_max (511 by
// default) and lists each one in use as /dev/ttysNNN.
func PtyUsage() (used, max int, ok bool) {
	m, err := unix.SysctlUint32("kern.tty.ptmx_max")
	if err != nil || m == 0 {
		return 0, 0, false
	}
	entries, err := os.ReadDir("/dev")
	if err != nil {
		return 0, 0, false
	}
	for _, e := range entries {
		if isPtyName(e.Name()) {
			used++
		}
	}
	return used, int(m), true
}

// isPtyName: ttys followed by digits only (ttys000, ttys512).
func isPtyName(name string) bool {
	if len(name) <= 4 || name[:4] != "ttys" {
		return false
	}
	for _, c := range name[4:] {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}
