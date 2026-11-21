package mygo

import "github.com/egoist/mygo/internal/platform"

// SetNativeLog sets a function that gets what the toolkit and web engine
// log below Go — on Linux, GLib's warnings, criticals and errors, and the
// text of a failed GLib assertion. fatal is true when the process aborts
// as fn returns, so fn writes synchronously: it is the only record of why
// the app went down. fn may be called on any thread, also one Go did not
// start, and must not call into package mygo. Logging goes on as before
// (to stderr); nil stops the calls.
func SetNativeLog(fn func(fatal bool, msg string)) {
	if fn == nil {
		platform.SetNativeLog(nil)
		return
	}
	platform.SetNativeLog(fn)
}
