package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// TestThemeTipShadowHasNoWideDarkHalo verifies that a dark-mode Element.Tooltip
// casts only a tight contact lift under the tooltip box — never a wide dark
// circular halo across the button and toolbar beneath it — and drops all blur
// in light mode (ui.FlatShadows).
func TestThemeTipShadowHasNoWideDarkHalo(t *testing.T) {
	theme.RegisterFonts()
	defer func(v bool) { ui.FlatShadows = v }(ui.FlatShadows)

	run := func(p *theme.Palette, flat bool, bg ui.Color) (nearDrop, farDrop int) {
		ui.FlatShadows = flat
		view := func(c *ui.Context) {
			ui.Themed(c, p.UI()).Children(func() {
				ui.Box(c).Size(300, 240).Background(bg).Children(func() {
					b := ui.ButtonBase(c.Key("copy-btn")).Absolute().Left(137).Top(130).Size(26, 26).Label("Copy").Tooltip("Copy")
					_ = b
				})
			})
		}
		tt := ui.NewTester(view, 300, 240)
		tt.Frame()
		tt.Move(150, 143)
		tt.Advance(250 * time.Millisecond)
		if !tt.HasText("Copy") {
			t.Fatalf("tooltip did not appear (dark=%v)", p.Dark)
		}
		r, ok := tt.Find("Copy")
		if !ok {
			t.Fatalf("tooltip text bounds not found (dark=%v)", p.Dark)
		}
		img := tt.Image()
		cx := int(r.X + r.W/2)
		// Walk down from the text bottom to find the tooltip's actual bottom border
		// (where the pixel leaves p.Popover / p.Border and hits the background/shadow).
		// The button starts at y=130 and Margin bottom is 6, so tip bottom is y=124.
		tipBottom := 124
		// Near: 1..3px below the tooltip's bottom edge (inside the 6px gap above the button).
		for dy := 1; dy <= 3; dy++ {
			px := img.RGBAAt(cx, tipBottom+dy)
			if d := int(bg.R) - int(px.R); d > nearDrop {
				nearDrop = d
			}
		}

		// Far probes where the old 44pt blur cast a wide black circle:
		// 1) over the button center below the tooltip, 2) below the button, 3) 20px left/right of the tooltip.
		tipLeft := int(r.X - 11)
		tipRight := int(r.X + r.W + 11)
		tipMidY := int(r.Y + r.H/2)
		probes := [][2]int{
			{cx, 143},
			{cx, 170},
			{tipLeft - 20, tipMidY},
			{tipRight + 20, tipMidY},
		}
		for _, pt := range probes {
			px := img.RGBAAt(pt[0], pt[1])
			if d := int(bg.R) - int(px.R); d > farDrop {
				farDrop = d
			}
		}
		return nearDrop, farDrop
	}

	// Dark mode: tight contact lift right under the tooltip, zero wide halo.
	nearDark, farDark := run(theme.Dark(), false, ui.RGB(48, 48, 54))
	if nearDark < 1 {
		t.Errorf("dark tooltip: expected subtle contact shadow right beneath tooltip, got drop=%d", nearDark)
	}
	if farDark > 0 {
		t.Errorf("dark tooltip: wide dark halo bled onto surrounding area (max RGB drop=%d, want 0)", farDark)
	}

	// Light mode: FlatShadows drops all blur (border-only).
	nearLight, farLight := run(theme.Light(), true, ui.RGB(255, 255, 255))
	if nearLight != 0 || farLight != 0 {
		t.Errorf("light tooltip: expected flat (0 drop), got near=%d far=%d", nearLight, farLight)
	}
}
