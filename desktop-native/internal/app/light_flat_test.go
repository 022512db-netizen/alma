package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// The light look has no shadow at all: a menu's FloatShadow and a blurred
// inset one are dropped as Shadow's are, so the floor under a popover stays
// the window's white; a zero-blur ring (a hairline, a focus ring) is kept.
func TestLightLookDropsEveryBlurredShadow(t *testing.T) {
	defer func(v bool) { ui.FlatShadows = v }(ui.FlatShadows)
	shot := func(flat bool) (under, ring uint32) {
		ui.FlatShadows = flat
		tt := ui.NewTester(func(c *ui.Context) {
			ui.Box(c).Size(200, 200).Background(ui.Hex("#ffffff")).Children(func() {
				ui.Box(c).Absolute().Left(40).Top(40).Size(80, 60).Background(ui.Hex("#ffffff")).
					FloatShadow(0, 16, 44, 0, ui.RGBA(0, 0, 0, 0.5)).FloatShadow(0, 2, 8, 0, ui.RGBA(0, 0, 0, 0.3))
				ui.Box(c).Absolute().Left(150).Top(40).Size(30, 30).Background(ui.Hex("#ffffff")).
					Shadow(0, 0, 0, 2, ui.RGBA(0, 0, 0, 1))
			})
		}, 200, 200)
		tt.Frame()
		img := tt.Image()
		r, _, _, _ := img.At(80, 112).RGBA() // 12px under the panel
		g, _, _, _ := img.At(149, 55).RGBA() // in the ring left of the small box
		return r >> 8, g >> 8
	}
	if under, _ := shot(false); under > 240 {
		t.Fatalf("without FlatShadows the panel cast nothing (%d): the probe is off", under)
	}
	under, ring := shot(true)
	if under < 254 {
		t.Fatalf("light look: a popover's FloatShadow still greys the window under it (%d)", under)
	}
	if ring > 40 {
		t.Fatalf("light look dropped a zero-blur ring too (%d): hairlines and focus rings must stay", ring)
	}
}

// The conversation pane draws on white in the light look, beside the pale
// grey sidebar, and the user's turn is the pill grey so it still shows.
func TestLightCanvasPalette(t *testing.T) {
	q := canvasPalette(paletteLight)
	if q.Background != ui.Hex("#ffffff") {
		t.Fatalf("light canvas %v, want white", q.Background)
	}
	if q.ChatUserBg == q.Background {
		t.Fatal("the user's turn is white on the white canvas")
	}
	if paletteLight.Background == q.Background || paletteLight.Sidebar == q.Background {
		t.Fatal("the window and sidebar must stay the pale grey that parts them from the canvas")
	}
	if canvasPalette(paletteDark) != paletteDark {
		t.Fatal("dark must draw the pane in its own palette")
	}
}

// The More menu is Magpie's .row-menu: its row hovers in the neutral
// --pill, not --sel's accent wash (a picker's chosen row).
func TestRowMenuHoverIsPill(t *testing.T) {
	if got := rowMenuHover(paletteLight); got != ui.Hex("#f1f1f4") {
		t.Fatalf("light row-menu hover %v, want --pill #f1f1f4", got)
	}
	if got := rowMenuHover(paletteDark); got != ui.Hex("#2d2d33") {
		t.Fatalf("dark row-menu hover %v, want --pill #2d2d33", got)
	}
}

// A dialog's backdrop in the light look is Magpie's .modal wash, .28
// black at most; dark keeps the deeper one, and a non-black tint is kept.
func TestLightScrimIsMagpieModal(t *testing.T) {
	defer func(v bool) { ui.FlatShadows = v }(ui.FlatShadows)
	ui.FlatShadows = true
	if got := lightScrim(ui.RGBA(0, 0, 0, 0.5)); got.A != 71 {
		t.Fatalf("light scrim alpha %d, want 71 (.28)", got.A)
	}
	if got := lightScrim(ui.RGBA(0, 0, 0, 0.1)); got.A != 26 {
		t.Fatalf("a lighter wash was deepened to %d", got.A)
	}
	if w := ui.RGBA(255, 255, 255, 0.6); lightScrim(w) != w {
		t.Fatal("a white frost tint was changed")
	}
	ui.FlatShadows = false
	if got := lightScrim(ui.RGBA(0, 0, 0, 0.5)); got.A != 128 {
		t.Fatalf("dark scrim changed to %d", got.A)
	}
}
