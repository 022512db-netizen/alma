package app

import (
	"image"
	"image/color"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"golang.org/x/image/vector"
)

// TestFa3AnnotateRoundJoin checks the flattened annotation's strokes
// join round, as ImageAnnotator's lineJoin = 'round': at a right-angle
// corner the pixel on the bisector, inside the half width, is covered,
// and the miter's tip beyond it is not.
func TestFa3AnnotateRoundJoin(t *testing.T) {
	z := vector.NewRasterizer(100, 100)
	gwStrokePoly(z, [][2]float32{{20, 80}, {50, 50}, {80, 80}}, 20, false)
	dst := image.NewAlpha(image.Rect(0, 0, 100, 100))
	z.Draw(dst, dst.Bounds(), image.NewUniform(color.Alpha{255}), image.Point{})
	if a := dst.AlphaAt(50, 42).A; a < 200 {
		t.Fatalf("round join not filled at the bisector: %d", a)
	}
	// The miter tip would reach y = 50 - 10*√2 ≈ 35.9.
	if a := dst.AlphaAt(50, 37).A; a > 0 {
		t.Fatalf("a miter, not a round join: %d", a)
	}
}

// TestFa3LiveIdleBars checks the headless strip keeps Electron's idle
// state: blank when opened, bars after a stop or a theme change, blank
// again after a resize.
func TestFa3LiveIdleBars(t *testing.T) {
	s := &gwlState{}
	if fa3LiveIdleBars(s, false, 400) {
		t.Fatal("bars on open")
	}
	s.playing = true
	if fa3LiveIdleBars(s, false, 400) {
		t.Fatal("idle bars while playing")
	}
	s.playing = false
	if !fa3LiveIdleBars(s, false, 400) || !fa3LiveIdleBars(s, false, 400) {
		t.Fatal("no bars after a stop")
	}
	if fa3LiveIdleBars(s, false, 420) {
		t.Fatal("bars kept across a resize")
	}
	if !fa3LiveIdleBars(s, true, 420) {
		t.Fatal("no bars after a theme change")
	}
}

// TestFa3ShareFling checks the Share preview glides on after a quick drag
// when zoomed in, on the frame clock, stays in bounds, and does not glide
// at the initial 0.5.
func TestFa3ShareFling(t *testing.T) {
	for _, zoom := range []float32{2, 0.5} {
		s := &qwShare{}
		s.sz.bw, s.sz.bh = 400, 300
		s.zoom = zoom
		var step func(box ui.Element)
		tt := ui.NewTester(func(c *ui.Context) {
			box := ui.Box(c.Key("b")).Size(400, 300)
			if fn := step; fn != nil {
				step = nil // once: a frame may settle into more
				fn(box)
			}
		}, 400, 300)
		do := func(fn func(box ui.Element)) {
			step = fn
			tt.Frame()
		}
		do(func(b ui.Element) { s.fa3FlingMove(b, 5, 0) })
		tt.Advance(8 * time.Millisecond)
		do(func(b ui.Element) { s.fa3FlingMove(b, 24, 0) })
		glides := false
		do(func(b ui.Element) { glides = s.fa3FlingRelease(b) })
		if zoom < 1 {
			if glides {
				t.Fatal("glide at scale 0.5")
			}
			continue
		}
		if !glides {
			t.Fatal("no glide after a quick drag")
		}
		x0 := s.panX
		tt.Advance(16 * time.Millisecond)
		on := false
		do(func(b ui.Element) { on = s.fa3FlingStep(b) })
		if !on || s.panX <= x0 {
			t.Fatalf("glide did not move: %v → %v", x0, s.panX)
		}
		for i := 0; i < 400 && on; i++ {
			tt.Advance(16 * time.Millisecond)
			do(func(b ui.Element) { on = s.fa3FlingStep(b) })
		}
		if on {
			t.Fatal("glide never ended")
		}
		if bx, _ := s.szBounds(2); s.panX > bx || s.panX < bx-1 {
			t.Fatalf("glide should rest at the bound %v: %v", bx, s.panX)
		}
	}
}

// TestFa3XlMinContent: a cell's min-content is its widest word, and the
// row-number column fits the widest row number.
func TestFa3XlMinContent(t *testing.T) {
	f := azXlFont(1)
	w := func(s string) float32 { v, _ := ui.ShapeText(s, f, 0).Size(); return v }
	if got, want := fa3XlWordW("Item 2028", f, map[string]float32{}), max(w("Item"), w("2028")); got != want {
		t.Fatalf("min-content %v, want %v", got, want)
	}
	for _, n := range []string{"2048", "2101", "1999"} {
		if nw := fa3XlNumW(2101, f); nw+0.01 < w(n) {
			t.Fatalf("number column %v narrower than %q (%v)", nw, n, w(n))
		}
	}
}
