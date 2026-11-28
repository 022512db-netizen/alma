//go:build linux && (amd64 || arm64)

package linux

import (
	"time"
	"unsafe"
)

// The idle time of an X11 desktop that has no idle D-Bus service (Xfce,
// MATE, i3…): XScreenSaverQueryInfo of libXss, which counts the input the
// X server saw. Not on Wayland, where an X client would only see its own
// windows' input through Xwayland.

var xss struct {
	loaded, ok bool

	allocInfo   func() ptr
	queryInfo   func(dpy ptr, drawable uint64, info ptr) int32
	defaultRoot func(dpy ptr) uint64
	free        func(p ptr) int32
	displayType func() uintptr
	xdisplay    func(display ptr) ptr
	info        ptr
}

func loadXss() bool {
	if xss.loaded {
		return xss.ok
	}
	xss.loaded = true
	x, err := open("libX11.so.6")
	if err != nil {
		return false
	}
	lib, err := open("libXss.so.1", "libXss.so")
	if err != nil {
		return false
	}
	ok := bind(lib, &xss.allocInfo, "XScreenSaverAllocInfo") &&
		bind(lib, &xss.queryInfo, "XScreenSaverQueryInfo") &&
		bind(x, &xss.defaultRoot, "XDefaultRootWindow") &&
		bind(x, &xss.free, "XFree") &&
		bind(libGDK, &xss.displayType, "gdk_x11_display_get_type") &&
		bind(libGDK, &xss.xdisplay, "gdk_x11_display_get_xdisplay")
	if !ok || !gTypeCheckInstanceIsA(gdkDisplayGetDefault(), xss.displayType()) {
		return false
	}
	if xss.info = xss.allocInfo(); xss.info == 0 {
		return false
	}
	xss.ok = true
	return true
}

// xssIdle runs on the main thread (PowerModule.IdleTime), as GDK's X
// display is used there.
func xssIdle() (time.Duration, bool) {
	if !loadXss() {
		return 0, false
	}
	dpy := xss.xdisplay(gdkDisplayGetDefault())
	if dpy == 0 || xss.queryInfo(dpy, xss.defaultRoot(dpy), xss.info) == 0 {
		return 0, false
	}
	// XScreenSaverInfo: Window window; int state, kind; unsigned long
	// til_or_since, idle (ms); unsigned long eventMask.
	info := *(*unsafe.Pointer)(unsafe.Pointer(&xss.info))
	ms := *(*uint64)(unsafe.Add(info, 24))
	return time.Duration(ms) * time.Millisecond, true
}
