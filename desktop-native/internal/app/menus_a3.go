package app

import (
	"encoding/json"
	"runtime"

	"github.com/egoist/mygo"
)

// gwmCloseWindow is the in-app ×'s window-close. The main window goes the
// way the window manager's close does (menusCloseHides): hidden (leaving
// full screen first, which otherwise leaves a black space on macOS) while
// Alma keeps running in the tray or the Dock, or closed, which quits Alma,
// when Close to tray is off (X, 2026-12-01: "Close to tray is off and
// closing the window still leaves Alma in the tray"). Any other window
// closes.
func gwmCloseWindow(w *mygo.Window) {
	a := menusApp
	if a == nil || a.win != w {
		w.Close()
		return
	}
	if s := &a.menus.sys; !menusCloseHides(runtime.GOOS, s.quitting, s.tray != nil,
		truthy(a.settingAt("general.closeToTray")), gwmHideWindowControls()) {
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

// menusA3CloseHook installs the main window's close handler: the
// window manager's close (Alt+F4, the taskbar's Close, a compositor's
// close keybind) hides the window instead of letting window-all-closed
// quit Alma when menusCloseHides says so.
func (a *App) menusA3CloseHook() {
	w := a.win
	if w == nil {
		return
	}
	w.OnClose(func(e *mygo.CloseEvent) {
		s := &a.menus.sys
		if menusCloseHides(runtime.GOOS, s.quitting, s.tray != nil,
			truthy(a.settingAt("general.closeToTray")), gwmHideWindowControls()) {
			e.PreventDefault()
			w.Hide()
		}
	})
	// Minimize to tray: off Windows' taskbar and Linux's panel into the
	// tray icon, which shows it again (menusShowWindow restores it).
	w.OnMinimize(func() {
		s := &a.menus.sys
		if menusMinimizeHides(runtime.GOOS, s.tray != nil, a.minimizeToTray()) {
			go mygo.RunOnMain(func() {
				if !w.IsDestroyed() && w.IsMinimized() {
					w.Hide()
				}
			})
		}
	})
}

// minimizeToTrayPath is where Minimize to tray is kept. Not
// general.minimizeToTray: Electron's General page saved the whole section
// with each change, its default included, and that default was true, so
// most profiles that ever ran Electron hold minimizeToTray: true nobody
// chose. Electron never acted on it; once the native app did (0.4.1388),
// minimizing (the − button, or a click on the taskbar button) took Alma
// off Windows' taskbar into the tray (X: @Suxinnai_, 2026-12-04). The
// setting starts again under a name only this app writes, off.
const minimizeToTrayPath = "general.minimizeHidesToTray"

// minimizeToTray is whether Minimize to tray is switched on.
func (a *App) minimizeToTray() bool { return truthy(a.settingAt(minimizeToTrayPath)) }

// menusMinimizeHides is whether minimizing the main window hides it into
// the tray: only with a tray icon to bring it back, and never on macOS,
// where a minimized window belongs in the Dock.
func menusMinimizeHides(goos string, tray, minimizeToTray bool) bool {
	return goos != "darwin" && tray && minimizeToTray
}

// menusCloseHides decides what the window manager's close does to the main
// window. A real quit (isIntentionalQuit) always closes. macOS keeps the
// app running in the Dock, as it always has. Elsewhere the window hides
// only into a tray icon, so that it can come back: when Close to tray is
// on, and on tiling compositors (main.ts win.on('close')), whose close
// keybind stands in for the in-app ×, which they do not draw.
func menusCloseHides(goos string, quitting, tray, closeToTray, tiling bool) bool {
	switch {
	case quitting:
		return false
	case goos == "darwin":
		return true
	case !tray:
		return false
	}
	return closeToTray || tiling
}

// Start minimized (general.startMinimized): how the first launch shows the
// main window.
const (
	startMinHide     = "hide"     // hidden: the tray icon, or macOS's Dock, shows it
	startMinMinimize = "minimize" // minimized: no tray icon to show it from
)

// startMinimizedMode reads Start minimized from the settings row: "" shows
// the window as usual. Without a tray icon (Hide tray icon, not on macOS,
// where the Dock icon stays) a hidden window could only come back by
// opening Alma again, so it starts minimized to the taskbar instead.
func startMinimizedMode(goos, settingsJSON string) string {
	var data struct {
		General map[string]any `json:"general"`
	}
	if settingsJSON == "" || json.Unmarshal([]byte(settingsJSON), &data) != nil ||
		!truthy(data.General["startMinimized"]) {
		return ""
	}
	if goos != "darwin" && truthy(data.General["hideTrayIcon"]) {
		return startMinMinimize
	}
	return startMinHide
}

// StartMinimized notes Start minimized for the first launch and reports
// whether main.go creates the main window hidden: it shows (or minimizes)
// only once the launch target opens, in gd1ShowLocal.
func (a *App) StartMinimized(settingsJSON string) bool {
	mode := startMinimizedMode(runtime.GOOS, settingsJSON)
	a.gd1.mu.Lock()
	a.gd1.startMin = mode
	a.gd1.mu.Unlock()
	return mode != ""
}
