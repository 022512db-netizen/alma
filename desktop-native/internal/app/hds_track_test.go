package app

import (
	"bytes"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/herdr"
)

// The sidebar switcher's capsule track: off by default on the flat
// Windows and Linux sidebars, on over macOS's, and either way when
// ui.sidebarSwitcherTrack says so. With it off, the strip of the capsule
// beside the thumb is the sidebar's own colour.
func TestHdsSwitcherTrack(t *testing.T) {
	if want := runtime.GOOS == "darwin"; hdsTrackDefault != want || settingsDefaults["ui.sidebarSwitcherTrack"] != want {
		t.Fatalf("default = %v / %v, want %v", hdsTrackDefault, settingsDefaults["ui.sidebarSwitcherTrack"], want)
	}
	for _, on := range []bool{false, true} {
		for _, dark := range []bool{false, true} {
			t.Setenv("ALMA_NATIVE_PREFS", t.TempDir()+"/ui-prefs.json")
			a := New()
			a.hds.reg = herdr.NewRegistry("http://127.0.0.1:1", hdmRemote(), hdsPrefs{})
			a.settingsTree = map[string]any{"ui": map[string]any{"sidebarSwitcherTrack": on}}
			if a.hdsTrackOn() != on {
				t.Fatalf("hdsTrackOn = %v, want %v", !on, on)
			}
			var bg ui.Color
			tt := ui.NewTester(func(c *ui.Context) {
				pl := a.palette(c)
				bg = pl.Background
				ui.Column(c).Fill().Background(pl.Background).Children(func() { a.hdsToggle(c, pl, 8) })
			}, 260, 60)
			tt.SetScale(2)
			tt.SetDark(dark)
			tt.Frame()
			r, ok := tt.Find("Herdr")
			if !ok {
				t.Fatalf("no Herdr segment; texts %v", tt.Texts())
			}
			img := tt.Image()
			// The column through "Herdr", above its text: only the track
			// (when on) draws there.
			d := func(x, y uint8) int { return max(int(x)-int(y), int(y)-int(x)) }
			x, plain := int((r.X+r.W/2)*2), true
			for y := 0; y < int(r.Y*2)-1; y++ {
				if px := img.RGBAAt(x, y); d(px.R, bg.R) > 1 || d(px.G, bg.G) > 1 || d(px.B, bg.B) > 1 {
					plain = false
				}
			}
			if plain == on {
				t.Errorf("track %v dark %v: column above Herdr plain = %v", on, dark, plain)
			}
			if dir := os.Getenv("ALMA_E2E_SHOTS"); dir != "" {
				var buf bytes.Buffer
				_ = png.Encode(&buf, img)
				name := map[bool]string{true: "switcher-track-on", false: "switcher-track-off"}[on] + map[bool]string{true: "-dark", false: "-light"}[dark]
				_ = os.WriteFile(filepath.Join(dir, name+".png"), buf.Bytes(), 0o644)
			}
			a.Close()
		}
	}
}
