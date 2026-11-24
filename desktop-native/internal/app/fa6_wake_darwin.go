//go:build darwin

package app

import (
	"sync"
	"time"

	"github.com/ebitengine/purego"
)

// fa6WakeDisplayNow lights the display as a key press would. Holding it
// awake (fa6KeepAwake) only stops it from going to sleep: a Mac whose
// display had already slept when the phone came to watch stayed dark, and
// the phone got black frames with its own pointer on them (Discord: Been).

var (
	wakeOnce      sync.Once
	wakeDeclare   func(name uintptr, userType uint32, id *uint32) int32
	wakeRelease   func(id uint32) int32
	wakeStrMake   func(alloc uintptr, s string, enc uint32) uintptr
	wakeCFRelease func(uintptr)
)

func fa6WakeDisplayNow() {
	wakeOnce.Do(func() {
		const rt = purego.RTLD_GLOBAL | purego.RTLD_NOW
		iokit, err := purego.Dlopen("/System/Library/Frameworks/IOKit.framework/IOKit", rt)
		if err != nil {
			return
		}
		cf, err := purego.Dlopen("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", rt)
		if err != nil {
			return
		}
		purego.RegisterLibFunc(&wakeDeclare, iokit, "IOPMAssertionDeclareUserActivity")
		purego.RegisterLibFunc(&wakeRelease, iokit, "IOPMAssertionRelease")
		purego.RegisterLibFunc(&wakeStrMake, cf, "CFStringCreateWithCString")
		purego.RegisterLibFunc(&wakeCFRelease, cf, "CFRelease")
	})
	if wakeDeclare == nil || wakeStrMake == nil {
		return
	}
	const utf8, userActiveLocal = 0x08000100, 0
	name := wakeStrMake(0, "Alma is sharing the screen", utf8)
	if name == 0 {
		return
	}
	defer wakeCFRelease(name)
	var id uint32
	if wakeDeclare(name, userActiveLocal, &id) == 0 {
		// The activity times out on its own; the display-sleep hold keeps
		// it lit from here.
		time.AfterFunc(5*time.Second, func() { wakeRelease(id) })
	}
}
