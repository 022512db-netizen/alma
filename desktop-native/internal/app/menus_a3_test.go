package app

import "testing"

// TestMenusCloseHides: the window manager's close (Alt+F4, KWin's ×, a
// tiling compositor's keybind) hides the main window into the tray when
// Close to tray is on or on tiling compositors, always on macOS, never
// without a tray icon and never during a real quit.
func TestMenusCloseHides(t *testing.T) {
	for _, c := range []struct {
		name                                string
		goos                                string
		quitting, tray, closeToTray, tiling bool
		want                                bool
	}{
		{"macOS keeps running", "darwin", false, false, false, false, true},
		{"macOS quit", "darwin", true, true, true, false, false},
		{"KDE default quits", "linux", false, true, false, false, false},
		{"KDE close to tray", "linux", false, true, true, false, true},
		{"close to tray without tray icon", "linux", false, false, true, false, false},
		{"tiling compositor", "linux", false, true, false, true, true},
		{"tiling compositor without tray", "linux", false, false, false, true, false},
		{"linux quit", "linux", true, true, true, true, false},
		{"windows close to tray", "windows", false, true, true, false, true},
		{"windows default quits", "windows", false, true, false, false, false},
	} {
		if got := menusCloseHides(c.goos, c.quitting, c.tray, c.closeToTray, c.tiling); got != c.want {
			t.Errorf("%s: menusCloseHides = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestStartMinimizedMode(t *testing.T) {
	for _, c := range []struct {
		goos, js, want string
	}{
		{"linux", ``, ""},
		{"linux", `not json`, ""},
		{"linux", `{"general":{"startMinimized":false}}`, ""},
		{"linux", `{"general":{"startMinimized":true}}`, startMinHide},
		{"windows", `{"general":{"startMinimized":true,"hideTrayIcon":false}}`, startMinHide},
		{"linux", `{"general":{"startMinimized":true,"hideTrayIcon":true}}`, startMinMinimize},
		{"windows", `{"general":{"startMinimized":true,"hideTrayIcon":true}}`, startMinMinimize},
		{"darwin", `{"general":{"startMinimized":true,"hideTrayIcon":true}}`, startMinHide},
	} {
		if got := startMinimizedMode(c.goos, c.js); got != c.want {
			t.Errorf("startMinimizedMode(%s, %s) = %q, want %q", c.goos, c.js, got, c.want)
		}
	}
}

// TestStartMinimizedFirstLaunch: with Start minimized the first launch
// leaves the window hidden; anything after it (the tray's Show Alma, the
// Dock, a second instance, the launch again) shows it, and so does a
// backend that failed to start, whose error shows in the window.
func TestStartMinimizedFirstLaunch(t *testing.T) {
	const on = `{"general":{"startMinimized":true}}`
	a := New()
	shown := 0
	a.gd1.showFn = func() { shown++ }

	if a.StartMinimized(`{"general":{"startMinimized":false}}`) {
		t.Fatal("Start minimized off: the window should be created shown")
	}
	a.gd1ShowLocal()
	if shown != 1 {
		t.Fatalf("Start minimized off: shown = %d, want 1", shown)
	}

	if !a.StartMinimized(on) {
		t.Fatal("Start minimized on: the window should be created hidden")
	}
	a.gd1ShowLocal()
	if shown != 1 {
		t.Fatalf("first launch with Start minimized: shown = %d, want 1 (stays hidden)", shown)
	}
	a.gd1ShowLocal()
	if shown != 2 {
		t.Fatalf("the launch again: shown = %d, want 2", shown)
	}

	a.StartMinimized(on)
	a.Gd1ShowLocal() // the backend failed
	if shown != 3 {
		t.Fatalf("backend error with Start minimized: shown = %d, want 3", shown)
	}

	a.StartMinimized(on)
	a.gd1OnActivate() // the Dock or a second instance before the launch
	a.gd1ShowLocal()
	if shown != 4 {
		t.Fatalf("activated before the launch: shown = %d, want 4", shown)
	}
}

// Minimize to tray hides only into a tray icon, and never on macOS.
func TestMenusMinimizeHides(t *testing.T) {
	for _, c := range []struct {
		goos          string
		tray, setting bool
		want          bool
	}{
		{"windows", true, true, true},
		{"linux", true, true, true},
		{"windows", true, false, false},
		{"windows", false, true, false},
		{"darwin", true, true, false},
	} {
		if got := menusMinimizeHides(c.goos, c.tray, c.setting); got != c.want {
			t.Errorf("%+v: %v", c, got)
		}
	}
}

// TestMinimizeToTrayIgnoresElectronDefault: Electron saved its default
// minimizeToTray: true into most profiles; that must not hide a minimized
// window off the taskbar. Only the native setting turns it on.
func TestMinimizeToTrayIgnoresElectronDefault(t *testing.T) {
	a := &App{}
	if a.minimizeToTray() {
		t.Fatal("no settings: Minimize to tray on")
	}
	a.settingsTree = map[string]any{"general": map[string]any{"minimizeToTray": true, "closeToTray": false}}
	if a.minimizeToTray() {
		t.Fatal("Electron's stored minimizeToTray: true switched Minimize to tray on")
	}
	a.settingsTree["general"].(map[string]any)["minimizeHidesToTray"] = true
	if !a.minimizeToTray() {
		t.Fatal("Minimize to tray switched on in Settings stays off")
	}
	if settingsDefaults[minimizeToTrayPath] != false {
		t.Fatalf("default = %v, want false", settingsDefaults[minimizeToTrayPath])
	}
}
