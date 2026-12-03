package app

import (
	"bytes"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/herdr"
)

// The sidebar switcher's capsule track: off by default everywhere (two
// quiet tabs, after Amp), and on when
// ui.sidebarSwitcherTrack says so. With it off, the strip of the capsule
// beside the thumb is the sidebar's own colour.
func TestHdsSwitcherTrack(t *testing.T) {
	if want := false; hdsTrackDefault != want || settingsDefaults["ui.sidebarSwitcherTrack"] != want {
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

// Without the capsule the tabs hug their words from the left, so the first
// tab's box starts 16pt in — on the line the computer's name, Boards and
// the group labels start on (8 + the header button's 8) — and the thumb
// covers the tab shown, not a third of the width. With the capsule they
// keep sharing the width in thirds.
func TestHdsSwitcherHugsLeft(t *testing.T) {
	for _, on := range []bool{false, true} {
		t.Setenv("ALMA_NATIVE_PREFS", t.TempDir()+"/ui-prefs.json")
		hdsNoOtherComputer(t)
		a := New()
		a.hds.reg = herdr.NewRegistry("http://127.0.0.1:1", hdmRemote(), hdsPrefs{})
		a.settingsTree = map[string]any{"ui": map[string]any{"sidebarSwitcherTrack": on}}
		a.navigate(a.hdsScreenPath()) // shown, its tab stays without a second computer
		tt := ui.NewTester(func(c *ui.Context) {
			pl := a.palette(c)
			ui.Column(c).Fill().Background(pl.Background).Children(func() { a.hdsToggle(c, pl, 8) })
		}, 280, 60)
		for range 4 {
			tt.Frame()
		}
		alma, ok1 := tt.Find("Alma")
		herd, ok2 := tt.Find("Herdr")
		desk, ok3 := tt.Find("Desktop")
		if !ok1 || !ok2 || !ok3 {
			t.Fatalf("track %v: missing tabs; texts %v", on, tt.Texts())
		}
		if on {
			if d := herd.W - alma.W; d > 1 || d < -1 {
				t.Errorf("track on: tabs not even thirds: Alma %v, Herdr %v", alma, herd)
			}
			a.Close()
			continue
		}
		if alma.X+6 != 16 {
			t.Errorf("track off: Alma's content starts at %v, want 16 (tab %v)", alma.X+6, alma)
		}
		if got := herd.X - (alma.X + alma.W); got != hdsSegGap {
			t.Errorf("track off: gap Alma→Herdr = %v, want %v", got, hdsSegGap)
		}
		if desk.X+desk.W > 280-10+0.5 {
			t.Errorf("track off: Desktop overflows: %v", desk)
		}
		if alma.W >= (280-20)/3 {
			t.Errorf("track off: Alma tab %v still a third of the width", alma)
		}
		a.Close()
	}
}

// hdsNoOtherComputer makes the remembered computers an empty list.
func hdsNoOtherComputer(t *testing.T) {
	s := &hoStore{path: filepath.Join(t.TempDir(), hoHostsFile), sealer: x3FakeSealer{ok: true}, now: time.Now}
	prev := hoStoreFn
	hoStoreFn = func() *hoStore { return s }
	t.Cleanup(func() { hoStoreFn = prev })
}

// Kayphoon: with only this computer, Remote Desktop would show the screen
// you are looking at, so the toggle has no Desktop tab until a second
// computer is added; Herdr off as well, Alma alone has no toggle at all.
func TestHdsDesktopTabNeedsAnotherComputer(t *testing.T) {
	hdsNoOtherComputer(t)
	t.Setenv("ALMA_NATIVE_PREFS", t.TempDir()+"/ui-prefs.json")
	a := New()
	defer a.Close()
	a.hds.reg = herdr.NewRegistry("http://127.0.0.1:1", hdmRemote(), hdsPrefs{})
	tt := ui.NewTester(func(c *ui.Context) {
		pl := a.palette(c)
		ui.Column(c).Fill().Background(pl.Background).Children(func() { a.hdsToggle(c, pl, 8) })
	}, 280, 60)
	for range 4 {
		tt.Frame()
	}
	if _, ok := tt.Find("Herdr"); !ok {
		t.Fatalf("no Herdr tab; texts %v", tt.Texts())
	}
	if _, ok := tt.Find("Desktop"); ok {
		t.Fatal("a Desktop tab with only this computer")
	}
	a.settingsTree = map[string]any{"general": map[string]any{"herdrEnabled": false}}
	for range 4 {
		tt.Frame()
	}
	if _, ok := tt.Find("Alma"); ok {
		t.Fatalf("a toggle with Alma alone; texts %v", tt.Texts())
	}
}

// Alex: with no Desktop tab, Alma and Herdr hugging their words left the
// room the third tab had standing empty. Two tabs share the row in halves,
// each from its left edge, and the thumb covers the half shown.
func TestHdsTwoTabsShareTheRow(t *testing.T) {
	hdsNoOtherComputer(t)
	t.Setenv("ALMA_NATIVE_PREFS", t.TempDir()+"/ui-prefs.json")
	a := New()
	defer a.Close()
	a.hds.reg = herdr.NewRegistry("http://127.0.0.1:1", hdmRemote(), hdsPrefs{})
	tt := ui.NewTester(func(c *ui.Context) {
		pl := a.palette(c)
		ui.Column(c).Fill().Background(pl.Background).Children(func() { a.hdsToggle(c, pl, 8) })
	}, 280, 60)
	for range 4 {
		tt.Frame()
	}
	alma, ok1 := tt.Find("Alma")
	herd, ok2 := tt.Find("Herdr")
	if !ok1 || !ok2 {
		t.Fatalf("missing tabs; texts %v", tt.Texts())
	}
	if alma.X+6 != 16 {
		t.Errorf("Alma's content starts at %v, want 16 (tab %v)", alma.X+6, alma)
	}
	if d := herd.W - alma.W; d > 1 || d < -1 {
		t.Errorf("tabs not even halves: Alma %v, Herdr %v", alma, herd)
	}
	if end := herd.X + herd.W; end < 280-10-1 {
		t.Errorf("Herdr ends at %v: room left empty on the right", end)
	}
	if dir := os.Getenv("ALMA_E2E_SHOTS"); dir != "" {
		var buf bytes.Buffer
		_ = png.Encode(&buf, tt.Image())
		_ = os.WriteFile(filepath.Join(dir, "switcher-two-tabs.png"), buf.Bytes(), 0o644)
	}
}
