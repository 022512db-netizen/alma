package app

import (
	"runtime"

	"github.com/egoist/mygo"
)

// gwmCloseWindow is the in-app ×'s window-close: the main window hides
// (leaving full screen first, which otherwise leaves a black space on
// macOS) and Alma keeps running in the tray; any other window closes.
func gwmCloseWindow(w *mygo.Window) {
	a := menusApp
	if a == nil || a.win != w {
		w.Close()
		return
	}
	if w.IsFullScreen() {
		done := false
		w.OnLeaveFullScreen(func() {
			if !done && !w.IsDestroyed() {
				done = true
				w.Hide()
			}
		})
		w.SetFullScreen(false)
		return
	}
	w.Hide()
}

// menusA3CloseHook: on tiling compositors (Linux, no in-app controls) the
// compositor's close keybind is the only way to close the window, so with
// a tray it hides instead of quitting (main.ts win.on('close')).
func (a *App) menusA3CloseHook() {
	if runtime.GOOS != "linux" {
		return
	}
	a.win.OnClose(func(e *mygo.CloseEvent) {
		s := &a.menus.sys
		if !s.quitting && s.tray != nil && gwmHideWindowControls() {
			e.PreventDefault()
			a.win.Hide()
		}
	})
}
