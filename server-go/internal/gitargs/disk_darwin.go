package gitargs

import "golang.org/x/sys/unix"

// oneThread is whether dir is on a disk of this Mac.
func oneThread(dir string) bool {
	if dir == "" {
		dir = "."
	}
	var st unix.Statfs_t
	return unix.Statfs(dir, &st) == nil && st.Flags&unix.MNT_LOCAL != 0
}
