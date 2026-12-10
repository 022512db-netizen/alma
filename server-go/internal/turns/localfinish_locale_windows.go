package turns

import (
	"syscall"
	"unsafe"
)

// On Windows ICU starts in the user's locale (GetUserDefaultLocaleName,
// en-US), whatever LANG says.
func init() { icuDefaultLocale = windowsICULocale }

var getUserDefaultLocaleName = syscall.NewLazyDLL("kernel32.dll").NewProc("GetUserDefaultLocaleName")

func windowsICULocale() (string, bool) {
	var buf [85]uint16 // LOCALE_NAME_MAX_LENGTH
	n, _, _ := getUserDefaultLocaleName.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if n == 0 {
		return "", false
	}
	return icuLocale(syscall.UTF16ToString(buf[:])), true
}
