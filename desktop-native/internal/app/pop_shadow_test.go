package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// TestPopShadowNoWideDarkHalo verifies that dark-mode floating menus/popovers
// cast a restrained, tucked elevation shadow right beneath the panel without
// bleeding a wide dark halo over surrounding text or toolbars, and drop all
// blur in light mode (ui.FlatShadows).
func TestPopShadowNoWideDarkHalo(t *testing.T) {
	theme.RegisterFonts()
	defer func(v bool) { ui.FlatShadows = v }(ui.FlatShadows)

	run := func(p *theme.Palette, flat bool, bg ui.Color) (nearDrop, farDrop int) {
		ui.FlatShadows = flat
		const w, h = 360, 280
		const boxL, boxT, boxW, boxH = 80, 50, 200, 120
		tt := ui.NewTester(func(c *ui.Context) {
			ui.Box(c).Size(w, h).Background(bg).Children(func() {
				ui.Overlay(c, func() {
					panel := popShadow(ui.Column(c.Key("pop-menu")).Absolute().
						Left(boxL).Top(boxT).Size(boxW, boxH).
						Radius(radiusXl).Border(1, p.Border).Background(p.Popover.Alpha(.95)).Clip(), p)
					panel.BackdropBlur(24)
				})
			})
		}, w, h)
		tt.Frame()
		img := tt.Image()
		cx := boxL + boxW/2
		boxBottom := boxT + boxH
		// Near: 1..6px below the panel's bottom edge.
		for dy := 1; dy <= 6; dy++ {
			px := img.RGBAAt(cx, boxBottom+dy)
			if d := int(bg.R) - int(px.R); d > nearDrop {
				nearDrop = d
			}
		}
		// Far: 32px outside each edge where the old 44pt blur cast a heavy smudge.
		probes := [][2]int{
			{cx, boxBottom + 32},
			{cx, boxT - 32},
			{boxL - 32, boxT + boxH/2},
			{boxL + boxW + 32, boxT + boxH/2},
		}
		for _, pt := range probes {
			px := img.RGBAAt(pt[0], pt[1])
			if d := int(bg.R) - int(px.R); d > farDrop {
				farDrop = d
			}
		}
		return nearDrop, farDrop
	}

	// Dark mode: subtle tucked shadow directly beneath the panel, zero wide halo.
	nearDark, farDark := run(theme.Dark(), false, ui.RGB(34, 34, 38))
	if nearDark < 1 || nearDark > 14 {
		t.Errorf("dark popover: near shadow RGB drop = %d, want subtle drop in [1, 14]", nearDark)
	}
	if farDark > 0 {
		t.Errorf("dark popover: wide dark halo bled 32px outside panel (max RGB drop=%d, want 0)", farDark)
	}

	// Light mode: FlatShadows drops all blur (border-only).
	nearLight, farLight := run(theme.Light(), true, ui.RGB(255, 255, 255))
	if nearLight != 0 || farLight != 0 {
		t.Errorf("light popover: expected flat (0 drop), got near=%d far=%d", nearLight, farLight)
	}
}

// TestMessageMenuRevealShadowContinuity verifies that during messageMenuReveal
// (combining Blur, Opacity, Scale, Translate, BackdropBlur, and popShadow), the
// shadow is not clipped into a hard black rectangle while Blur > 0 and never
// pops when Blur crosses zero at u=0.65.
func TestMessageMenuRevealShadowContinuity(t *testing.T) {
	theme.RegisterFonts()
	defer func(v bool) { ui.FlatShadows = v }(ui.FlatShadows)
	ui.FlatShadows = false

	p := theme.Dark()
	bg := ui.RGB(34, 34, 38)
	const w, h = 360, 280
	const boxL, boxT, boxW, boxH = 80, 50, 200, 120

	renderAt := func(u float32) (belowDrop int) {
		op, y, sc, blur := messageMenuReveal(u, 0)
		tt := ui.NewTester(func(c *ui.Context) {
			ui.Box(c).Size(w, h).Background(bg).Children(func() {
				ui.Overlay(c, func() {
					panel := popShadow(ui.Column(c.Key("reveal-menu")).Absolute().
						Left(boxL).Top(boxT).Size(boxW, boxH).
						Radius(radiusXl).Border(1, p.Border).Background(p.Popover.Alpha(.95)).Clip(), p)
					panel.TransformOrigin(0.5, 1).Opacity(op).Scale(sc, sc).Translate(0, y)
					if blur > 0.05 {
						panel.Blur(blur)
					}
					panel.BackdropBlur(24)
					panel.Children(func() {
						ui.Text(c, "Copy as Markdown").FontSize(12).TextColor(p.PopoverForeground)
					})
				})
			})
		}, w, h)
		tt.Frame()
		img := tt.Image()
		// Probe 6px below the panel bottom (outside box + 3*blur when blur ≈ 0.2).
		px := img.RGBAAt(boxL+boxW/2, boxT+boxH+6)
		return int(bg.R) - int(px.R)
	}

	// At u=0.35, op≈0.97, blur≈0.18 (>0.05): previously paintEffect clipped the
	// shadow tightly at box + 3*blur (~0.5px), leaving 0 drop 6px below the box
	// while concentrating dark shadow pixels in the rounded corner spandrels.
	midDrop := renderAt(0.35)
	restDrop := renderAt(1.0)
	if restDrop < 2 {
		t.Fatalf("rest shadow drop 6px below menu = %d, want >= 2", restDrop)
	}
	if midDrop < restDrop/2 {
		t.Fatalf("mid-reveal shadow clipped while Blur > 0: u=0.35 drop=%d vs rest drop=%d", midDrop, restDrop)
	}
}
