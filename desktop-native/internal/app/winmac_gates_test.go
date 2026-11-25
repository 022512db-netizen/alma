package app

import (
	"strings"
	"testing"

	"github.com/yetone/alma/desktop-native/internal/herdr"
)

// Windows and Linux leave out what only macOS can do, and spell keys
// the PC way (Discord: sukkk).
func TestWinMacGates(t *testing.T) {
	for _, id := range []string{"computer-use", "appshots", "permissions"} {
		if settingsTabShownOn("windows", id) || settingsTabShownOn("linux", id) {
			t.Errorf("%s shown off macOS", id)
		}
		if !settingsTabShownOn("darwin", id) {
			t.Errorf("%s hidden on macOS", id)
		}
	}
	for _, id := range []string{"general", "activity", "mobileRelay", "keybindings"} {
		if !settingsTabShownOn("windows", id) {
			t.Errorf("%s hidden on Windows", id)
		}
	}
	for in, want := range map[string]string{
		"Switch sidebar (⌘⇧A)": "Switch sidebar (Ctrl+Shift+A)",
		"⌥C":                   "Alt+C",
		"Back (⌘⌫)":            "Back (Ctrl+Backspace)",
		"Rotate (⌘← ⌘→)":       "Rotate (Ctrl+← Ctrl+→)",
		"no keys":              "no keys",
	} {
		if got := pcKeyGlyphs(in, "Ctrl"); got != want {
			t.Errorf("pcKeyGlyphs(%q) = %q, want %q", in, got, want)
		}
	}
	if got := pcKeyGlyphs("⌃⌘↑", "Alt"); got != "Ctrl+Alt+↑" {
		t.Errorf("simulator volume = %q", got)
	}
	// Ctrl+Alt+↑ on a PC is the simulator's ⌃⌘↑.
	k := hdtSimLocalKey("windows", herdr.KeyPress{Ctrl: true, Alt: true, Code: "ArrowUp"})
	if hdtSimShortcut(k, false) != "volumeUp" {
		t.Errorf("Ctrl+Alt+↑ off macOS = %q", hdtSimShortcut(k, false))
	}
	if k := hdtSimLocalKey("windows", herdr.KeyPress{Ctrl: true, Code: "KeyS"}); hdtSimShortcut(k, false) != "screenshot" {
		t.Error("Ctrl+S off macOS is not Screenshot")
	}
	if k := hdtSimLocalKey("darwin", herdr.KeyPress{Ctrl: true, Code: "KeyS"}); hdtSimShortcut(k, false) != "" {
		t.Error("⌃S on macOS took Screenshot")
	}
	for _, goos := range []string{"windows", "linux"} {
		if h := activitySensitiveAppsHint(goos); strings.Contains(h, "bundle") {
			t.Errorf("%s sensitive-apps hint names bundle IDs: %q", goos, h)
		}
		if strings.Contains(activitySensitiveAppsPlaceholder(goos), "com.apple") {
			t.Errorf("%s placeholder is macOS bundle IDs", goos)
		}
	}
}
