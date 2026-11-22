package app

import (
	"runtime"

	"github.com/egoist/mygo"
)

// general.dockIconWithWindows: with "Hide Dock icon" on, the icon still
// shows while a window is open and goes again when the last one closes
// (macOS), so the open window can be found in the Dock and in Cmd+Tab
// while the app otherwise lives in the menu bar.
//
// A window counts when it is shown or minimized and belongs in the Dock:
// not a panel (Quick Chat, notifications) and not one kept out of the
// taskbar (overlays, picture in picture, flyouts).

// dockWindowsHooked is whether dockWindowsSetup has run.
var dockWindowsHooked bool

// dockWindowsSetup follows every window, the ones already open and the
// ones still to come. Called once, at startup.
func (a *App) dockWindowsSetup() {
	if runtime.GOOS != "darwin" || dockWindowsHooked {
		return
	}
	dockWindowsHooked = true
	for _, w := range mygo.Windows() {
		a.dockWindowsHook(w)
	}
	mygo.App.OnWindowCreated(a.dockWindowsHook)
	a.dockWindowsSync()
}

func (a *App) dockWindowsHook(w *mygo.Window) {
	// Later: a window that closes is still listed while its handlers run,
	// and Show/Hide may report before the window has changed.
	later := func() { go mygo.RunOnMain(a.dockWindowsSync) }
	w.OnShow(later)
	w.OnHide(later)
	w.OnMinimize(later)
	w.OnRestore(later)
	w.OnClosed(later)
}

// dockWindowOpen is whether a window that belongs in the Dock is open.
func dockWindowOpen() bool {
	for _, w := range mygo.Windows() {
		if w.IsDestroyed() || w.IsPanel() || w.SkipsTaskbar() {
			continue
		}
		if w.IsVisible() || w.IsMinimized() {
			return true
		}
	}
	return false
}

// dockWindowsSync shows or hides the Dock icon for the windows open now,
// when the Dock icon is hidden and follows the windows. Main thread.
func (a *App) dockWindowsSync() {
	if runtime.GOOS != "darwin" || !mygo.App.IsReady() || a.settingsTree == nil {
		return
	}
	if !truthy(a.settingAt("general.hideDockIcon")) {
		return // the Dock icon stays; setDockVisible already showed it
	}
	want := truthy(a.settingAt("general.dockIconWithWindows")) && dockWindowOpen()
	if want == !a2DockHidden {
		return
	}
	setDockVisible(want)
}

// dockWindowsChanged applies a change of hideDockIcon or
// dockIconWithWindows made in Settings.
func dockWindowsChanged() {
	if a := menusApp; a != nil {
		a.dockWindowsSync()
	}
}
