package app

import (
	"log"
	"runtime"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// Chromium on macOS draws overlay scroll bars that show while a page
// scrolls, not while the pointer rests on it; the native views match.
func init() { ui.ScrollbarsOnScroll = runtime.GOOS == "darwin" }

// The almaApp bridge calls the General settings make (window.almaApp.*),
// against the running application. Headless (tests) they do nothing.

func openExternal(url string) {
	if !mygo.App.IsReady() {
		return
	}
	if err := mygo.Shell.OpenExternal(url); err != nil {
		log.Printf("open %s: %v", url, err)
	}
}

// setDockVisible is setDockVisibility: an accessory app has no Dock icon.
func setDockVisible(v bool) {
	if !mygo.App.IsReady() {
		return
	}
	a2DockHidden = !v // a2_shortcuts.go
	if v {
		mygo.App.SetActivationPolicy(mygo.ActivationPolicyRegular)
	} else {
		mygo.App.SetActivationPolicy(mygo.ActivationPolicyAccessory)
	}
}

// setTrayVisible, setAutoStart and setAppIcon act on the running app
// (menus_sys.go).
func setTrayVisible(v bool) { menusSetTrayVisible(v) }
func setAutoStart(v bool)   { menusSetAutoStart(v) }
func setAppIcon(k string)   { menusSetAppIcon(k); go appIconSync(k, true) }
