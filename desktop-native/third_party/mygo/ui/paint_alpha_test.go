package ui

import (
	"bytes"
	"testing"
	"time"
)

// TestPaintAlphaRepaintsAlone: an element fading as it paints (PaintAlpha)
// pulses without building the view, its text and icon faded as Opacity
// fades them, and asks for nothing once fn stops asking.
func TestPaintAlphaRepaintsAlone(t *testing.T) {
	bg, fg := Hex("#18181b"), Hex("#f4f4f5")
	builds, pulsing := 0, true
	alpha := func(p *Painter) float32 {
		ms := p.Now().UnixMilli() % 1000
		if !pulsing {
			return 1
		}
		p.After(50 * time.Millisecond)
		return 0.3 + 0.7*float32(ms)/1000
	}
	view := func(c *Context) {
		builds++
		Column(c).Fill().Background(bg).Padding(8).Gap(8).Children(func() {
			Text(c, "Pulsing title").Label("pulse").FontSize(14).TextColor(fg).PaintAlpha(alpha)
			Text(c, "Still").Label("still").FontSize(14).TextColor(fg)
		})
	}
	tt := NewTester(view, 200, 80)
	tt.SetRefreshRate(60)
	tt.Frame()
	r, ok := tt.Find("pulse")
	if !ok {
		t.Fatal("no pulse")
	}
	s, _ := tt.Find("still")
	b0 := builds
	a0, s0 := cropRectRGBA(tt.Image(), r, 1), cropRectRGBA(tt.Image(), s, 1)
	tt.Advance(300 * time.Millisecond)
	a1, s1 := cropRectRGBA(tt.Image(), r, 1), cropRectRGBA(tt.Image(), s, 1)
	if builds != b0 {
		t.Errorf("view built %d times while the title pulsed, want 0", builds-b0)
	}
	if bytes.Equal(a0, a1) {
		t.Error("the title did not fade")
	}
	if !bytes.Equal(s0, s1) {
		t.Error("the still text changed")
	}

	// Faded as Opacity fades it: the same pixels at the same alpha.
	same := func(paint bool) []byte {
		tt := NewTester(func(c *Context) {
			Column(c).Fill().Background(bg).Padding(8).Children(func() {
				el := Text(c, "Pulsing title").Label("pulse").FontSize(14).TextColor(fg)
				if paint {
					el.PaintAlpha(func(*Painter) float32 { return .55 })
				} else {
					el.Opacity(.55)
				}
			})
		}, 200, 80)
		tt.Frame()
		r, _ := tt.Find("pulse")
		return cropRectRGBA(tt.Image(), r, 1)
	}
	if !bytes.Equal(same(true), same(false)) {
		t.Error("PaintAlpha(.55) paints otherwise than Opacity(.55)")
	}

	pulsing = false
	tt.Invalidate()
	tt.Advance(100 * time.Millisecond)
	if tt.FramePending() {
		t.Error("still asks for frames once the pulse stopped asking")
	}
}
