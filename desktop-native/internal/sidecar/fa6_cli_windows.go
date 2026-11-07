//go:build windows

package sidecar

import (
	"log"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows/registry"
)

// fa6EnsureUserPath appends dir to the user's PATH (HKCU\Environment), as
// origin's ensureWindowsUserPath, and tells running programs (Explorer:
// terminals started afterwards) that the environment changed.
func fa6EnsureUserPath(dir string) {
	k, err := registry.OpenKey(registry.CURRENT_USER, "Environment", registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		log.Printf("cli: PATH: %v", err)
		return
	}
	defer k.Close()
	v, typ, err := k.GetStringValue("Path")
	if err != nil && err != registry.ErrNotExist {
		log.Printf("cli: PATH: %v", err)
		return
	}
	if fa6PathHas(v, dir) {
		return
	}
	next := dir
	if strings.TrimSpace(v) != "" {
		next = strings.TrimRight(v, ";") + ";" + dir
	}
	if typ == registry.SZ {
		err = k.SetStringValue("Path", next)
	} else {
		err = k.SetExpandStringValue("Path", next)
	}
	if err != nil {
		log.Printf("cli: PATH: %v", err)
		return
	}
	env, _ := syscall.UTF16PtrFromString("Environment")
	var result uintptr
	syscall.NewLazyDLL("user32.dll").NewProc("SendMessageTimeoutW").Call(
		0xffff, 0x001A, 0, uintptr(unsafe.Pointer(env)), 0x0002, 5000, uintptr(unsafe.Pointer(&result))) // HWND_BROADCAST, WM_SETTINGCHANGE, SMTO_ABORTIFHUNG
	log.Printf("cli: added %s to the user's PATH", dir)
}
