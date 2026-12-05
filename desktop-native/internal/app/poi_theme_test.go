package app

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

// The POI schemes (Discord: pseudoyu) are more than colours: each wears
// the Win98 chrome in POI's own colours, square, until a style is saved.
func TestPOIThemes(t *testing.T) {
	listed := map[string]string{}
	for _, it := range tcThemeList {
		listed[it.name] = it.typ
	}
	for name, typ := range map[string]string{"poi-light": "light", "poi-machine": "dark", "poi-samaritan": "dark"} {
		if b := tcThemes[name]; b == nil || b.Type != typ || listed[name] != typ {
			t.Fatalf("%s: scheme %v, listed %q", name, b, listed[name])
		}
	}

	cases := []struct {
		name, mode string
		dark       bool
		primary    string
		sel        string
	}{
		{"poi-light", "light", false, "#0e0e0d", "#f2e02a"},
		{"poi-machine", "dark", true, "#f2e02a", "#f2e02a"},
		{"poi-samaritan", "dark", true, "#e3202b", "#e3202b"},
	}
	for _, tc := range cases {
		a, _ := liveApp()
		a.themeSetting = tc.mode
		a.settingsTree = map[string]any{"general": map[string]any{"theme": tc.mode},
			"themeConfig": map[string]any{"lightTheme": "poi-light", "darkTheme": tc.name}}
		if tc.mode == "light" {
			a.settingsTree["themeConfig"].(map[string]any)["darkTheme"] = "poi-machine"
		}
		s := a.tcStyleOf(tc.name)
		if s.chrome != "win98" || !s.square || !s.poi {
			t.Fatalf("%s: default style %+v", tc.name, s)
		}
		if a.retroName(tc.dark) != "win98" || !a.retroCustom(tc.dark) {
			t.Fatalf("%s: chrome %q", tc.name, a.retroName(tc.dark))
		}
		pal, th := a.tcPalette(tc.dark)
		if pal == nil || th == nil || pal.Primary != ui.Hex(tc.primary) || !th.SquareCorners {
			t.Fatalf("%s: palette %+v", tc.name, pal)
		}
		if th.Font == gwmTahoma {
			t.Fatalf("%s: Tahoma instead of IBM Plex Sans or the system font", tc.name)
		}

		tt := ui.NewTester(a.View, 1200, 800)
		for i := 0; i < 6; i++ {
			tt.Frame()
		}
		if w3Cur.poi != poiChromes[tc.name] || w3Cur.sk.menuHi != ui.Hex(tc.sel) || w3FieldBg() == w3Cur.t.highlight && tc.name != "poi-light" {
			t.Fatalf("%s: chrome not POI's: %+v", tc.name, w3Cur.sk)
		}
		if out := os.Getenv("ALMA_E2E_SHOTS"); out != "" {
			if f, err := os.Create(filepath.Join(out, tc.name+".png")); err == nil {
				png.Encode(f, tt.Image())
				f.Close()
			}
		}

		// A saved style replaces POI's own.
		a.settingsTree["themeConfig"].(map[string]any)["styles"] = map[string]any{tc.name: tcStyle{}.value()}
		if s := a.tcStyleOf(tc.name); s.chrome != "" || s.poi {
			t.Fatalf("%s: saved style ignored: %+v", tc.name, s)
		}
	}
}
