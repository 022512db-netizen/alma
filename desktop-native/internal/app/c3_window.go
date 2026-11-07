package app

import (
	"runtime"

	"github.com/egoist/mygo"
)

// main.ts tray "Show Alma" / double-click / activate: a destroyed main
// window is created again (createWindow()) instead of nothing happening.
// The main window can go while the app stays up when another window keeps
// it alive (Windows' Alt+F4, a window manager's close with Quick Chat or
// the Settings window open).

// c3MainWindowNew builds the main window; main.go hands it over.
var c3MainWindowNew func() *mygo.Window

// C3SetMainWindowFactory records how the main window is built, so it can
// be built again.
func (a *App) C3SetMainWindowFactory(fn func() *mygo.Window) { c3MainWindowNew = fn }

// c3RecreateMain builds the main window again when it has been destroyed,
// with the close behaviour SetupSystem gave the first one.
func (a *App) c3RecreateMain() bool {
	if c3MainWindowNew == nil || a.win == nil || !a.win.IsDestroyed() {
		return false
	}
	w := c3MainWindowNew()
	a.Attach(w)
	if runtime.GOOS == "darwin" {
		w.OnClose(func(e *mygo.CloseEvent) {
			if !a.menus.sys.quitting {
				e.PreventDefault()
				w.Hide()
			}
		})
	}
	a.menusA3CloseHook()
	w.Show()
	w.Focus()
	return true
}
