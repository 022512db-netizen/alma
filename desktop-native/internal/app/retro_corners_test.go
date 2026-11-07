package app

import "testing"

// TestRetroSquareCorners: a retro Windows theme squares every corner
// (win98.css's family-wide border-radius:0); others keep their radii.
func TestRetroSquareCorners(t *testing.T) {
	for name, want := range map[string]bool{"win98": true, "winxp": true, "nord": false} {
		if tcThemes[name] == nil {
			t.Fatalf("no %s theme", name)
		}
		a := &App{settingsTree: map[string]any{"themeConfig": map[string]any{"lightTheme": name}}}
		_, u := a.tcPalette(false)
		if u == nil {
			t.Fatalf("%s: no theme", name)
		}
		if u.SquareCorners != want || (want && u.Radius != 0) {
			t.Errorf("%s: SquareCorners=%v Radius=%v", name, u.SquareCorners, u.Radius)
		}
	}
}

// TestThemePreviewOverride: another client's theme_preview wins over the
// saved theme until cleared; null previews the default theme.
func TestThemePreviewOverride(t *testing.T) {
	a := &App{settingsTree: map[string]any{"themeConfig": map[string]any{"lightTheme": "nord"}}}
	d := a.tcStore()
	w98 := "win98"
	d.preview, d.gen = &w98, d.gen+1
	if _, u := a.tcPalette(false); u == nil || !u.SquareCorners {
		t.Fatal("win98 preview not applied")
	}
	none := ""
	d.preview, d.gen = &none, d.gen+1
	if p, _ := a.tcPalette(false); p != nil {
		t.Fatal("null preview should be the built-in theme")
	}
	d.preview, d.gen = nil, d.gen+1
	if _, u := a.tcPalette(false); u == nil || u.SquareCorners {
		t.Fatal("saved nord theme not restored")
	}
}
