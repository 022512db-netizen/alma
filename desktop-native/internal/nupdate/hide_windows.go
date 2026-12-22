//go:build windows

package nupdate

import "syscall"

// hideDir marks an update's work folder hidden, as its leading dot does
// elsewhere: Explorer showed .Alma.update-N as a plain folder (Discord:
// 小布haly).
func hideDir(path string) {
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return
	}
	attrs, err := syscall.GetFileAttributes(p)
	if err != nil {
		return
	}
	_ = syscall.SetFileAttributes(p, attrs|syscall.FILE_ATTRIBUTE_HIDDEN)
}
