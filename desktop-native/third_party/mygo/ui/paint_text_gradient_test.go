package ui

import (
	"bytes"
	"testing"
	"time"
)

// alma patch: a gradient moving over a text (PaintTextGradient) paints the
// text again alone, straight into the window, and looks as the same
// gradient set when the view is built.
func TestPaintTextGradientRepaintsAlone(t *testing.T) {
	bg, fg := Hex("#18181b"), Hex("#f4f4f5")
	builds, paints, stillPaints, moving := 0, 0, 0, true
	sweep := func(p *Painter, box Rect) LinearGradient {
		paints++
		if box.W < 20 || box.H < 8 {
			t.Errorf("the gradient's box is %v", box)
		}
		if moving {
			p.AnimationFrameRate(30)
		}
		at := float32(p.Now().UnixMilli()%1000) / 1000
		return LinearGradient{Angle: 90, Stops: []GradientStop{{fg.Alpha(.3), 0}, {fg, at}, {fg.Alpha(.3), 1}}}
	}
	view := func(c *Context) {
		builds++
		Column(c).Fill().Background(bg).Padding(8).Gap(8).Children(func() {
			Text(c, "Working on it").Label("sweep").FontSize(14).TextColor(fg).PaintTextGradient(sweep)
			Box(c.Key("still")).Size(20, 20).Draw(func(p *Painter, r Rect) {
				stillPaints++
				p.Fill(r, Hex("#22c55e"), 4)
			})
		})
	}
	tt := NewTester(view, 200, 80)
	tt.SetRefreshRate(120)
	tt.Frame()
	r, ok := tt.Find("sweep")
	if !ok {
		t.Fatal("no text")
	}
	b0, p0, s0 := builds, paints, stillPaints
	was := cropRectRGBA(tt.Image(), r, 1)
	tt.Advance(500 * time.Millisecond)
	if builds != b0 || stillPaints != s0 {
		t.Errorf("while the gradient moved: %d builds, %d paints of the still sibling, want none", builds-b0, stillPaints-s0)
	}
	if n := paints - p0; n < 10 || n > 20 {
		t.Errorf("the text painted %d times in 500ms at 30 a second", n)
	}
	if bytes.Equal(was, cropRectRGBA(tt.Image(), r, 1)) {
		t.Error("the gradient stood still")
	}
	if n := len(tt.rt.scene.Canvases); n != 0 {
		t.Errorf("the text draws through %d canvases, want none", n)
	}
	moving = false
	tt.Invalidate()
	tt.Advance(100 * time.Millisecond)
	if tt.FramePending() {
		t.Error("still asks for frames once the gradient stopped asking")
	}

	still := LinearGradient{Angle: 90, Stops: []GradientStop{{fg.Alpha(.3), 0}, {fg, .5}, {fg.Alpha(.3), 1}}}
	same := func(paint bool) []byte {
		tt := NewTester(func(c *Context) {
			Column(c).Fill().Background(bg).Padding(8).Children(func() {
				el := Text(c, "Working on it").Label("sweep").FontSize(14).TextColor(fg)
				if paint {
					el.PaintTextGradient(func(*Painter, Rect) LinearGradient { return still })
				} else {
					el.TextLinearGradient(still)
				}
			})
		}, 200, 80)
		tt.Frame()
		r, _ := tt.Find("sweep")
		return cropRectRGBA(tt.Image(), r, 1)
	}
	if !bytes.Equal(same(true), same(false)) {
		t.Error("PaintTextGradient paints otherwise than TextLinearGradient")
	}
}
