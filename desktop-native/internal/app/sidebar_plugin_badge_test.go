package app

import (
	"path/filepath"
	"testing"
)

// The sidebar's plugin update badge is off until Settings → General →
// Advanced turns it on; the switch is kept in the native prefs.
func TestSettingsPluginBadgeSwitch(t *testing.T) {
	t.Setenv("ALMA_NATIVE_PREFS", filepath.Join(t.TempDir(), "ui-prefs.json"))
	sAdvOpen = map[string]bool{}
	t.Cleanup(func() { sAdvOpen = map[string]bool{} })
	if sbPluginBadgeOn() {
		t.Fatal("the plugin badge is on by default")
	}
	const title = "Show plugin update badge in the sidebar"
	sh := newSettingsHarness(t, "general", 4000)
	sh.frames(20)
	if sh.tt.HasText(title) {
		t.Fatal("the badge switch shows while Advanced is shut")
	}
	sh.click(t, "Advanced")
	sh.frames(30)
	sh.clickSwitch(t, title)
	sh.frames(5)
	if !sbPluginBadgeOn() {
		t.Fatal("the switch did not turn the badge on")
	}
	sh.clickSwitch(t, title)
	sh.frames(5)
	if sbPluginBadgeOn() {
		t.Fatal("the switch did not turn the badge off")
	}
}
