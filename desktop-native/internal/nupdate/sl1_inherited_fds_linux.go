//go:build linux

package nupdate

import (
	"os"
	"strconv"
	"syscall"
)

// KeepInheritedFDs marks every file descriptor above stderr that Alma
// was started with close-on-exec, so Alma keeps it but no process Alma
// starts inherits it. Call it first thing in main, before any child.
//
// An AppImage's type 2 runtime forks a FUSE process that serves the image
// and execs Alma with the read end of a "keepalive" pipe open (and fd 1023,
// a directory on the mount), neither close-on-exec. The FUSE process
// unmounts and exits only when that read end is closed everywhere. Go's
// os/exec closes only close-on-exec descriptors in a child, so every child
// held it: the update helper and the new AppImage it relaunches, alma-server,
// a herdr server, a terminal's shell. After each self-update the old
// version's runtime stayed alive in fuse_dev_do_read with the replaced,
// unlinked AppImage open (~226 MiB a version), one more for every update,
// until the newest Alma exited (Discord: Kano, tangcuyu).
func KeepInheritedFDs() {
	d, err := os.Open("/proc/self/fd")
	if err != nil {
		return
	}
	names, _ := d.Readdirnames(-1)
	d.Close() // opened close-on-exec by Go; closed before it is swept
	for _, n := range names {
		fd, err := strconv.Atoi(n)
		if err != nil || fd <= 2 {
			continue
		}
		syscall.CloseOnExec(fd) // a descriptor closed since the listing: EBADF, nothing to do
	}
}
