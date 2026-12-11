//go:build windows

package ghstatus

import (
	"os/exec"
	"syscall"
)

// notDir is libuv's test: GetFileAttributesW succeeds without the
// directory bit (a link is taken as it is, not followed).
func notDir(p string) bool {
	u, err := syscall.UTF16PtrFromString(p)
	if err != nil {
		return false
	}
	a, err := syscall.GetFileAttributes(u)
	return err == nil && a&syscall.FILE_ATTRIBUTE_DIRECTORY == 0
}

// hideWindow keeps gh's console from flashing up.
func hideWindow(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true} }
