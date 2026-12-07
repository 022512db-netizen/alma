package linux

// On X11, gtk_window_present stamps its activation request with the last
// input event this process saw. When Alma is brought back by something the
// user did in another process (a second launch from the dock, the app grid
// or a terminal, or the tray icon's menu), that stamp predates the user's
// last action, and mutter's focus-stealing prevention refuses it: a
// minimized window stays minimized and only flags "demands attention", so
// the dock icon seemed to do nothing until Alma was quit from the tray
// (Discord: SongRenShuo, Ubuntu 24.04 GNOME on X11). Presenting with the X
// server's current time, as Chromium's X11 activation does, is always
// newer than that action.

var x11Present struct {
	loaded, ok      bool
	serverTime      func(gdkWin ptr) uint32
	presentWithTime func(win ptr, timestamp uint32)
	getEvents       func(gdkWin ptr) int32
	setEvents       func(gdkWin ptr, mask int32)
	startupComplete func(id *byte)
}

// gdkPropertyChangeMask is GDK_PROPERTY_CHANGE_MASK:
// gdk_x11_get_server_time waits for a PropertyNotify on the window, and
// hangs without it.
const gdkPropertyChangeMask = 1 << 16

func loadX11Present() bool {
	p := &x11Present
	if !p.loaded {
		p.loaded = true
		p.ok = bind(libGDK, &p.serverTime, "gdk_x11_get_server_time") &&
			bind(libGTK, &p.presentWithTime, "gtk_window_present_with_time") &&
			bind(libGDK, &p.getEvents, "gdk_window_get_events") &&
			bind(libGDK, &p.setEvents, "gdk_window_set_events")
		if !bind(libGDK, &p.startupComplete, "gdk_notify_startup_complete_with_id") {
			p.startupComplete = nil
		}
	}
	return p.ok
}

// present raises and focuses the window, as gtk_window_present does.
func (w *window) present() {
	if w.b.onX11 && loadX11Present() {
		if gdkWin := gtkWidgetGetWindow(w.win); gdkWin != 0 {
			p := &x11Present
			if ev := p.getEvents(gdkWin); ev&gdkPropertyChangeMask == 0 {
				p.setEvents(gdkWin, ev|gdkPropertyChangeMask)
			}
			p.presentWithTime(w.win, p.serverTime(gdkWin))
			return
		}
	}
	gtkWindowPresent(w.win)
}

// x11StartupComplete ends the launch feedback (the busy cursor, the dock's
// spinner) of a second launch on X11, whose window is one already open.
func x11StartupComplete(id string) {
	if id != "" && theBackend != nil && theBackend.onX11 && loadX11Present() && x11Present.startupComplete != nil {
		x11Present.startupComplete(cs(id))
	}
}
