package app

import "testing"

// TestTcShowModeSwitchesToThePickedMode: a dark theme picked while the app
// is light puts the app in dark, so the pick shows (Discord: ekozhan); a
// pick for the appearance on screen leaves System or Soft Dark alone.
func TestTcShowModeSwitchesToThePickedMode(t *testing.T) {
	a := New()
	t.Cleanup(a.Close)
	a.sw.set("general.theme", "system")
	a.tcShowMode(false, false)
	if got := a.sw.str("general.theme"); got != "system" {
		t.Fatalf("a light pick on a light screen: general.theme = %q, want system", got)
	}
	a.tcShowMode(true, false)
	if got := a.sw.str("general.theme"); got != "dark" {
		t.Fatalf("a dark pick on a light screen: general.theme = %q, want dark", got)
	}
	a.sw.set("general.theme", "soft-dark")
	a.tcShowMode(true, true)
	if got := a.sw.str("general.theme"); got != "soft-dark" {
		t.Fatalf("a dark pick on Soft Dark: general.theme = %q, want soft-dark", got)
	}
	a.tcShowMode(false, true)
	if got := a.sw.str("general.theme"); got != "light" {
		t.Fatalf("a light pick on a dark screen: general.theme = %q, want light", got)
	}
}
