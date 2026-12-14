package ui

import (
	"fmt"
	"math"
	"testing"
	"time"
)

// When repaintParts overflows an atlas (e.g. from an animated path Draw
// callback), repaintFrame must paint the whole window before MakeRoom so
// existing cached icons and glyphs stay marked used, are kept in lasting
// storage instead of demoted back to transient, and the atlas grows for the
// full scene instead of thrashing.
func TestRepaintPartsOverflowPreservesIconsAndGrowsAtlas(t *testing.T) {
	piSVG := MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><path fill="currentColor" d="M4 4h16v16H4z"/></svg>`))
	clSVG := MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><path fill="currentColor" d="M12 2L22 12L12 22L2 12Z"/></svg>`))

	bg := Hex("#18181b")
	fg := Hex("#f4f4f5")

	// Fill the initial 256×256 atlas close to full with static text + icons,
	// then run an animated path Draw callback during repaintParts that
	// pushes MaskAtlas past capacity.
	var step int
	overflowOn := false
	view := func(c *Context) {
		Column(c).Fill().Background(bg).Padding(8).Gap(4).Children(func() {
			Row(c.Key("icons")).Gap(8).AlignItems(Center).Children(func() {
				Icon(c, piSVG).Size(14, 14).TextColor(fg)
				Icon(c, clSVG).Size(14, 14).TextColor(fg)
				Text(c, "Lead panel icons stay cached").FontSize(13).TextColor(fg)
			})
			for i := 0; i < 6; i++ {
				Text(c, fmt.Sprintf("ABCDEFGHIJKLMNOPQRSTUVWXYZ 0123456789 line %d", i)).
					FontSize(float32(12 + i*2)).TextColor(fg)
			}
			// Animated path Draw callback that allocates distinct masks during
			// repaintParts once overflowOn is armed.
			Box(c.Key("anim")).Size(180, 180).Draw(func(pt *Painter, r Rect) {
				if overflowOn {
					step++
					for k := 0; k < 24; k++ {
						rad := float32(45) + float32(step*24+k)*0.25
						pt.FillPath(new(Path).Circle(r.X+90, r.Y+90, rad), fg.Alpha(.2))
					}
				}
				pt.AnimationFrameRate(30)
			})
		})
	}

	tt := NewTester(view, 480, 360)
	tt.SetScale(2)
	tt.h.hz = 60
	tt.Frame()

	// Advance once so static icons are promoted from transient to lasting.
	tt.Advance(34 * time.Millisecond)
	if tt.rt.transient {
		tt.Advance(34 * time.Millisecond)
	}
	if tt.rt.transient {
		t.Fatal("static icons were not promoted to lasting before overflow test")
	}

	overflowOn = true
	startGen := tt.h.last.MaskAtlas.Generation()
	sawGenJump := false
	for i := 0; i < 60; i++ {
		pp0 := tt.rt.partPaints
		tt.Advance(34 * time.Millisecond)
		s := tt.h.last
		if tt.rt.text.Full() {
			t.Fatalf("step %d: text atlas still full after MakeRoom retry", i)
		}
		if s.MaskAtlas.Generation() != startGen {
			if tt.rt.partPaints == pp0 {
				t.Fatalf("step %d: expected overflow to happen during repaintParts (partPaints stayed %d)", i, pp0)
			}
			sawGenJump = true
			if tt.rt.transient {
				t.Fatalf("step %d: static icons were evicted and demoted to transient during repaintParts MakeRoom (gen %d->%d, atlas %dx%d)",
					i, startGen, s.MaskAtlas.Generation(), s.MaskAtlas.W, s.MaskAtlas.H)
			}
			break
		}
	}
	if !sawGenJump {
		t.Fatal("expected MaskAtlas to overflow during repaintParts in this test")
	}
}

// Animated breathing dots drawn via Painter.Fill (OpFill SDF circles) must
// never mutate MaskAtlas across sustained frames.
func TestOpFillBreathingDotsZeroAtlasChurn(t *testing.T) {
	piSVG := MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><path fill="currentColor" d="M4 4h16v16H4z"/></svg>`))
	bg := Hex("#18181b")
	fg := Hex("#f4f4f5")

	view := func(c *Context) {
		Column(c).Fill().Background(bg).Padding(12).Gap(6).Children(func() {
			for i := 0; i < 8; i++ {
				phase := float64(i) * 0.17
				Row(c.Key(fmt.Sprintf("r-%d", i))).Gap(8).AlignItems(Center).Children(func() {
					Icon(c, piSVG).Size(12, 12).TextColor(fg.Alpha(.4))
					Text(c, fmt.Sprintf("Thread %d", i)).FontSize(13).TextColor(fg)
					Box(c.Key("dot")).Size(12, 12).Draw(func(pt *Painter, r Rect) {
						cx, cy := r.X+r.W/2, r.Y+r.H/2
						tm := float64(pt.Now().UnixMilli()%1600)/1600 + phase
						v := float32(.5 - .5*math.Cos(2*math.Pi*tm))
						hr := 3 + 3*v
						if c := fg.Alpha(.18 * (1 - v)); c.A > 0 {
							pt.Fill(Rect{X: cx - hr, Y: cy - hr, W: 2 * hr, H: 2 * hr}, c, hr)
						}
						pt.Fill(Rect{X: cx - 3, Y: cy - 3, W: 6, H: 6}, fg, 3)
						pt.AnimationFrameRate(30)
					})
				})
			}
		})
	}

	tt := NewTester(view, 360, 360)
	tt.SetScale(2)
	tt.h.hz = 120
	tt.Frame()
	// Let static icons promote from transient to lasting.
	tt.Advance(34 * time.Millisecond)
	tt.Advance(34 * time.Millisecond)

	gen0 := tt.h.last.MaskAtlas.Generation()
	ver0 := tt.h.last.MaskAtlas.Version()
	paints0 := tt.rt.paints

	for i := 0; i < 120; i++ {
		tt.Advance(33 * time.Millisecond)
	}

	if got := tt.h.last.MaskAtlas.Generation(); got != gen0 {
		t.Fatalf("MaskAtlas generation changed from %d to %d during OpFill breathing dots", gen0, got)
	}
	if got := tt.h.last.MaskAtlas.Version(); got != ver0 {
		t.Fatalf("MaskAtlas version changed from %d to %d during OpFill breathing dots", ver0, got)
	}
	if got := tt.rt.paints; got != paints0 {
		t.Fatalf("full repaints increased from %d to %d during OpFill breathing dots", paints0, got)
	}
}
