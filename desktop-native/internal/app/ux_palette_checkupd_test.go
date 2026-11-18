package app

import "testing"

// After T3Code #31957: the palette's Check for Updates checks, rather
// than only opening About for the button to be pressed.
func TestPaletteCheckForUpdatesChecks(t *testing.T) {
	a, _ := liveApp()
	old := aboutUpdatesEnabled
	defer func() { aboutUpdatesEnabled = old; aboutUpd = aboutUpdate{} }()
	aboutUpdatesEnabled = func() bool { return true }
	aboutUpd = aboutUpdate{status: "update-downloaded", version: "9.9.9"}
	a.paletteAction(&paletteActionItem{id: "action:check-updates"})
	if aboutUpd.status != "update-downloaded" {
		t.Fatalf("a staged update was checked over: %q", aboutUpd.status)
	}
	aboutUpd = aboutUpdate{}
	a.paletteAction(&paletteActionItem{id: "action:check-updates"})
	if aboutUpd.status != "checking" || !pageState[aboutPage](&a.sw, "about").checking {
		t.Fatalf("status %q: the action did not start a check", aboutUpd.status)
	}
}
