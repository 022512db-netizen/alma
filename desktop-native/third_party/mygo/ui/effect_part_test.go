package ui

import (
	"bytes"
	"testing"
	"time"
)

// alma patch: an effect asking for its next frame from PaintEffect paints
// again alone, as a Draw callback does: the view is not built, a still
// sibling is not painted again, and each paint shows the effect's time.
type timedFx struct{ paints *int }

func (timedFx) EffectMargin() Point { return Point{} }

func (fx timedFx) PaintEffect(p *Painter, box Rect, content *Bitmap, inset Point) {
	*fx.paints++
	a := float32(0.2 + 0.8*float64(p.Now().UnixMilli()%1000)/1000.0)
	p.Alpha(a, func() { p.Image(content, box, FillBox) })
	p.AnimationFrameRate(30)
}

func TestEffectRepaintsAlone(t *testing.T) {
	builds, fxPaints, stillPaints := 0, 0, 0
	view := func(c *Context) {
		builds++
		Column(c).Fill().Background(Hex("#18181b")).Padding(8).Gap(8).Children(func() {
			Box(c.Key("fx")).Size(40, 20).Label("fx").Background(Hex("#f4f4f5")).Effect(timedFx{&fxPaints})
			Box(c.Key("still")).Size(20, 20).Draw(func(p *Painter, r Rect) {
				stillPaints++
				p.Fill(r, Hex("#22c55e"), 4)
			})
		})
	}
	tt := NewTester(view, 120, 80)
	tt.SetRefreshRate(120)
	tt.Frame()
	r, ok := tt.Find("fx")
	if !ok {
		t.Fatal("no fx element")
	}
	b0, f0, s0 := builds, fxPaints, stillPaints
	pix0 := cropRectRGBA(tt.Image(), r, 1)
	tt.Advance(500 * time.Millisecond)
	if builds != b0 {
		t.Errorf("view built %d times while the effect moved, want 0", builds-b0)
	}
	if n := fxPaints - f0; n < 10 || n > 20 {
		t.Errorf("effect painted %d times in 500ms at 30 a second", n)
	}
	if stillPaints != s0 {
		t.Errorf("still sibling painted %d more times", stillPaints-s0)
	}
	if bytes.Equal(pix0, cropRectRGBA(tt.Image(), r, 1)) {
		t.Error("the effect's pixels did not change")
	}
}

// plainFx draws its content as it is, asking for no frame.
type plainFx struct{}

func (plainFx) EffectMargin() Point { return Point{} }

func (plainFx) PaintEffect(p *Painter, box Rect, content *Bitmap, inset Point) {
	p.Image(content, box, FillBox)
}

// alma patch: an effect over a kept element (Cache) has its content drawn
// once: building the view again draws no canvas until the content changes.
func TestEffectOfKeptContentAtRest(t *testing.T) {
	ink := "#f4f4f5"
	tt := NewTester(func(c *Context) {
		Box(c).Fill().Background(Hex("#18181b")).Padding(8).Children(func() {
			Box(c.Key("fx")).Size(40, 20).Label("fx").Background(Hex(ink)).Cache().Effect(plainFx{})
		})
	}, 120, 80)
	tt.Frame()
	drawn := func() int { return len(tt.rt.scene.Canvases) }
	tt.Invalidate()
	tt.Frame()
	if n := drawn(); n != 0 {
		t.Errorf("%d canvases drawn for a view built the same, want none", n)
	}
	r, _ := tt.Find("fx")
	before := cropRectRGBA(tt.Image(), r, 1)
	ink = "#22c55e"
	tt.Frame()
	if n := drawn(); n != 1 {
		t.Errorf("%d canvases drawn once the content changed, want 1", n)
	}
	if bytes.Equal(before, cropRectRGBA(tt.Image(), r, 1)) {
		t.Error("the new content does not show")
	}
}
