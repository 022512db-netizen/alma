package app

import (
	"runtime"
	"testing"

	"github.com/egoist/mygo/ui"
)

// generalSearchCases are a query for each row on General and the anchor
// the row carries; goos limits a case to the OS that shows the row.
var generalSearchCases = []struct{ query, anchor, goos string }{
	{"tool model", "settings-general-tool-model", ""},
	{"vision", "settings-general-vision-model", ""},
	{"coding agent", "settings-general-coding-agent", ""},
	{"open workspaces", "settings-general-editor", ""},
	{"language", "settings-general-language", ""},
	{"translate", "settings-general-translate-to", ""},
	{"app icon", "settings-general-app-icon", ""},
	{"auto start", "settings-general-startup", ""},
	{"start minimized", "settings-general-start-minimized", ""},
	{"minimize to", "settings-general-window", ""},
	{"close to", "settings-general-close-to-tray", ""},
	{"tray icon", "settings-general-hide-tray-icon", ""},
	{"tray icon style", "settings-general-tray-icon-style", "windows"},
	{"dock", "settings-general-hide-dock-icon", "darwin"},
	{"quit", "settings-general-confirm-quit", "darwin"},
	{"shell", "settings-general-windows-shell", "windows"},
	{"hide quick chat", "settings-general-quick-chat", ""},
	{"screen context", "settings-general-screen-context", "darwin"},
	{"ambient", "settings-general-ambient-mode", ""},
	{"title instructions", "settings-general-title-instructions", ""},
	{"tool model thinking", "settings-general-tool-thinking", ""},
	{"auto-approve", "settings-general-permissions", ""},
	{"herdr only", "settings-general-herdr", ""},
	{"notify when", "settings-general-herdr-notifications", ""},
	{"notification sound", "settings-general-notification-sound", ""},
	{"analytics", "settings-general-analytics", ""},
	{"plugin update badge", "settings-general-plugin-badge", ""},
	{"idle agents", "settings-general-agent-sleep", ""},
	{"log folder", "settings-general-logs", ""},
}

// Every General setting is found by the settings search, and choosing it
// draws and scrolls to its row; one inside Advanced opens the fold first,
// any other leaves the fold shut.
func TestSettingsGeneralSearchReachesEveryRow(t *testing.T) {
	sAdvOpen = map[string]bool{}
	t.Cleanup(func() { sAdvOpen = map[string]bool{} })
	covered := map[string]bool{}
	for _, tc := range generalSearchCases {
		covered[tc.anchor] = true
	}
	for id := range generalAdvancedAnchors {
		if !covered[id] {
			t.Errorf("Advanced row %q has no search case", id)
		}
	}

	sh := newSettingsHarness(t, "general", 740)
	sh.frames(20)
	for _, tc := range generalSearchCases {
		if tc.goos != "" && tc.goos != runtime.GOOS {
			continue
		}
		sAdvOpen = map[string]bool{}
		var hit *settingsHit
		for _, h := range sh.a.settingsSearch(tc.query) {
			if h.tab == "general" && h.anchor == tc.anchor {
				h := h
				hit = &h
				break
			}
		}
		if hit == nil {
			t.Errorf("%q finds no General hit for %s", tc.query, tc.anchor)
			continue
		}
		sh.a.settingsJump(*hit)
		sh.frames(3)
		if a2Anc.id != tc.anchor || a2Anc.reveal {
			t.Errorf("%q: row %s was not drawn (anchor %q, reveal %v)", tc.query, tc.anchor, a2Anc.id, a2Anc.reveal)
		}
		if got, want := sAdvOpen["general"], generalAdvancedAnchors[tc.anchor]; got != want {
			t.Errorf("%q: Advanced open = %v, want %v", tc.query, got, want)
		}
		sh.frames(300) // the highlight ends
	}
}

// Advanced starts shut and opens on a click; its rows draw only then.
func TestSettingsGeneralAdvancedFold(t *testing.T) {
	sAdvOpen = map[string]bool{}
	t.Cleanup(func() { sAdvOpen = map[string]bool{} })
	sh := newSettingsHarness(t, "general", 2400)
	sh.frames(20)
	if sh.tt.HasText("Start minimized to system tray") || sh.tt.HasText("Title instructions") {
		t.Fatalf("Advanced rows show while it is shut: %q", sh.tt.Texts())
	}
	sh.click(t, "Advanced")
	sh.frames(30)
	for _, s := range []string{"Start minimized to system tray", "Title instructions", "App Icon"} {
		if !sh.tt.HasText(s) {
			t.Errorf("no %q in the open fold: %q", s, sh.tt.Texts())
		}
	}
	if sh.putCount() != 0 {
		t.Fatalf("opening Advanced saved: %d", sh.putCount())
	}
}

// Opening the Activity Recorder page fills in its defaults without
// saving them; only an edit saves.
func TestSettingsActivityOpenNoSave(t *testing.T) {
	sh := newSettingsHarness(t, "activity", 900)
	sh.frames(60)
	if n := sh.putCount(); n != 0 {
		t.Fatalf("opening Activity Recorder sent %d saves", n)
	}
	if sh.a.sw.dirty() {
		t.Fatal("opening Activity Recorder left the window dirty")
	}
	if sh.a.activityCfg() == nil {
		t.Fatal("no activity defaults to bind to")
	}
}

// ⌘F moves to the search box even from a text field in the page.
func TestSettingsCmdFFromTextField(t *testing.T) {
	sAdvOpen = map[string]bool{"general": true}
	t.Cleanup(func() { sAdvOpen = map[string]bool{} })
	sh := newSettingsHarness(t, "general", 2400)
	sh.frames(20)
	r, ok := sh.tt.Find("Resize") // the Title instructions box's grip
	if !ok {
		t.Fatalf("no Title instructions box: %q", sh.tt.Texts())
	}
	sh.tt.ClickAt(r.X-100, r.Y)
	sh.frames(3)
	sh.tt.Type("x")
	sh.frames(3)
	if got := sh.a.sw.str(ux25TitlePath); got != "x" {
		t.Fatalf("the box did not take the typing: %q", got)
	}
	sh.tt.Key(0, ui.KeySlash) // typed into the box, not a search shortcut
	sh.frames(3)
	if sh.a.sw.search != "" {
		t.Fatalf("/ in a text field went to the search: %q", sh.a.sw.search)
	}
	sh.tt.Key(ui.Cmd, ui.KeyF)
	sh.frames(3)
	sh.tt.Type("dock")
	sh.frames(3)
	if sh.a.sw.search != "dock" {
		t.Fatalf("search = %q after ⌘F and typing", sh.a.sw.search)
	}
}
