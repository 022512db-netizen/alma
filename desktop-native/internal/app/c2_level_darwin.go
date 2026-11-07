//go:build darwin

package app

import (
	"github.com/ebitengine/purego/objc"
	"github.com/egoist/mygo"
)

// c2ScreenSaverLevel is setAlwaysOnTop(true, 'screen-saver'): NSWindow
// level 1000 (NSScreenSaverWindowLevel), above the menu bar and pop-up
// menus, where mygo's AlwaysOnTop stops at the floating level (3).
func c2ScreenSaverLevel(w *mygo.Window) {
	if w == nil {
		return
	}
	h := w.NativeHandle()
	if h == 0 {
		return
	}
	mygo.RunOnMain(func() { objc.ID(h).Send(objc.RegisterName("setLevel:"), 1000) })
}
