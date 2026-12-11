//go:build windows

package fsbrowse

import (
	"io/fs"
	"syscall"
)

// winEntryKind is libuv's scandir type on Windows: any reparse point is a
// link, a device is neither, then the directory bit.
func winEntryKind(e fs.DirEntry) (dir, link, ok bool) {
	info, err := e.Info()
	if err != nil {
		return false, false, false
	}
	d, isData := info.Sys().(*syscall.Win32FileAttributeData)
	if !isData {
		return false, false, false
	}
	a := d.FileAttributes
	switch {
	case a&syscall.FILE_ATTRIBUTE_REPARSE_POINT != 0:
		return false, true, true
	case a&0x40 != 0: // FILE_ATTRIBUTE_DEVICE
		return false, false, true
	}
	return a&syscall.FILE_ATTRIBUTE_DIRECTORY != 0, false, true
}
