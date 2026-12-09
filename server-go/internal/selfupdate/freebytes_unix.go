//go:build !windows

package selfupdate

import "golang.org/x/sys/unix"

// FreeBytes is freeBytes: the space left for this user on dir's file
// system (statfs' bavail × bsize); ok false when it can't tell.
func FreeBytes(dir string) (float64, bool) {
	var st unix.Statfs_t
	if err := unix.Statfs(dir, &st); err != nil {
		return 0, false
	}
	return float64(st.Bavail) * float64(st.Bsize), true
}
