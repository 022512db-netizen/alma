package app

import (
	"strings"
	"testing"
)

// The window opens in the color theme picked for its mode, read with the
// launch settings, not in the built-in one until the backend answers.
func TestUx21LaunchColorTheme(t *testing.T) {
	a := New()
	a.Gd1LaunchTheme(`{"general":{"theme":"dark"},"themeConfig":{"darkTheme":"nord","lightTheme":"paper"}}`)
	bg := a.WindowBackground()
	if bg == gd1BgDark || !strings.HasPrefix(bg, "#") {
		t.Fatalf("background %q, want nord's", bg)
	}
	if pal, _ := a.tcPalette(true); pal == nil {
		t.Fatal("no palette before the backend's settings")
	}
	a.themeSetting = "system"
	if bg := a.WindowBackground(); !strings.HasPrefix(bg, "light-dark(#") || strings.Contains(bg, gd1BgDark) || strings.Contains(bg, gd1BgLight) {
		t.Fatalf("system: %q", bg)
	}
	// The backend's settings take over.
	a.settingsTree = map[string]any{}
	if pal, _ := a.tcPalette(true); pal != nil {
		t.Fatal("launch theme outlived the backend's settings")
	}
	b := New()
	b.Gd1LaunchTheme(`{"general":{"theme":"dark"}}`)
	if bg := b.WindowBackground(); bg != gd1BgDark {
		t.Fatalf("built-in: %q", bg)
	}
}
