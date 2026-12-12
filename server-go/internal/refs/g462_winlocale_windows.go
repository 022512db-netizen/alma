package refs

import (
	"syscall"
	"unsafe"
)

func init() { nodeWinLocale = windowsUserLocale }

var getUserDefaultLocaleName = syscall.NewLazyDLL("kernel32.dll").NewProc("GetUserDefaultLocaleName")

// windowsUserLocale is the user's locale name (en-US), as ICU reads it.
func windowsUserLocale() (string, bool) {
	var buf [85]uint16 // LOCALE_NAME_MAX_LENGTH
	n, _, _ := getUserDefaultLocaleName.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if n == 0 {
		return "", false
	}
	return syscall.UTF16ToString(buf[:]), true
}
