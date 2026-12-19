package app

import (
	"bytes"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/yetone/alma/desktop-native/internal/i18n"
)

// Settings → General → New workspaces open in (Discord: xy): Herdr Core
// unless asked, stored as general.herdrNewWorkspacesOnTui, which the
// server's newWorkspacesOnTui reads.
func TestHdsNewWorkspacesRow(t *testing.T) {
	if v, ok := settingsDefaults[hdsNewWorkspacesOnTuiPath]; !ok || v != false {
		t.Fatalf("settingsDefaults[%q] = %#v (ok=%v), want false", hdsNewWorkspacesOnTuiPath, v, ok)
	}
	if !slices.Contains(settingsResetPaths["general"], hdsNewWorkspacesOnTuiPath) {
		t.Fatalf("%q missing from settingsResetPaths[general]", hdsNewWorkspacesOnTuiPath)
	}
	prev := i18n.Language()
	i18n.SetLanguage("en")
	t.Cleanup(func() { i18n.SetLanguage(prev) })
	t.Setenv("ALMA_NATIVE_PREFS", filepath.Join(t.TempDir(), "ui-prefs.json"))

	sh := newSettingsHarness(t, "general", 2600)
	sh.frames(10)
	if !sh.tt.HasText("New workspaces open in") || !sh.tt.HasText("Herdr Core") {
		t.Fatalf("row missing in Settings -> General: %v", sh.tt.Texts())
	}
	sh.a.sw.set(hdsNewWorkspacesOnTuiPath, true)
	sh.frames(6)
	if sh.a.sw.get(hdsNewWorkspacesOnTuiPath) != true || !sh.tt.HasText("herdr TUI") {
		t.Fatalf("herdr TUI not shown after picking it: %v", sh.tt.Texts())
	}
	if dir := os.Getenv("ALMA_SHOTS"); dir != "" {
		var b bytes.Buffer
		_ = png.Encode(&b, sh.tt.Image())
		_ = os.WriteFile(filepath.Join(dir, "new-workspaces-row.png"), b.Bytes(), 0o644)
	}
}
