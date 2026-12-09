package platform

import "sync/atomic"

// NativeLogFunc gets a message the toolkit or web engine logged: a
// warning, a critical, or an error, fatal when the process aborts right
// after it returns (GLib's g_error and failed assertions).
type NativeLogFunc func(fatal bool, msg string)

var nativeLog atomic.Pointer[NativeLogFunc]

// SetNativeLog sets where backends send native log messages; nil drops
// them.
func SetNativeLog(fn NativeLogFunc) {
	if fn == nil {
		nativeLog.Store(nil)
		return
	}
	nativeLog.Store(&fn)
}

// NativeLog sends a native log message to the function SetNativeLog set.
// Any thread.
func NativeLog(fatal bool, msg string) {
	if fn := nativeLog.Load(); fn != nil {
		(*fn)(fatal, msg)
	}
}

var displayLost atomic.Pointer[func()]

// SetDisplayLost sets what runs when the window system dropped the
// app's connection and the toolkit is about to end the process (GDK on
// Wayland: g_message, then _exit(1)); nil clears it.
func SetDisplayLost(fn func()) {
	if fn == nil {
		displayLost.Store(nil)
		return
	}
	displayLost.Store(&fn)
}

// DisplayLost runs the function SetDisplayLost set. Any thread.
func DisplayLost() {
	if fn := displayLost.Load(); fn != nil {
		(*fn)()
	}
}
