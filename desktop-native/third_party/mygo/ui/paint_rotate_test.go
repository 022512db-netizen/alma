package ui

import (
	"bytes"
	"testing"
	"time"
)

var spinTestSVG = MustParseSVG([]byte(`<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><path d="M21 12a9 9 0 1 1-6.219-8.56"/></svg>`))

// TestSpinningRepaintsAlone: an Icon spinning as it paints (Spinning)
// turns without building the view, on the endless animations' grid (30
// frames a second, 10 behind another app), the rest of the window still.
func TestSpinningRepaintsAlone(t *testing.T) {
	bg, fg := Hex("#18181b"), Hex("#f4f4f5")
	builds := 0
	view := func(c *Context) {
		builds++
		Column(c).Fill().Background(bg).Padding(8).Gap(8).Children(func() {
			Icon(c, spinTestSVG).Size(16, 16).Label("spin").TextColor(fg).Spinning("spin", time.Second)
			Text(c, "Still").Label("still").FontSize(14).TextColor(fg)
		})
	}
	for _, focused := range []bool{true, false} {
		builds = 0
		tt := NewTester(view, 200, 80)
		tt.SetRefreshRate(120)
		tt.SetFocused(focused)
		tt.Frame()
		r, ok := tt.Find("spin")
		if !ok {
			t.Fatal("no spinner")
		}
		s, _ := tt.Find("still")
		b0, pp0 := builds, tt.rt.partPaints
		i0, s0 := cropRectRGBA(tt.Image(), r, 1), cropRectRGBA(tt.Image(), s, 1)
		tt.Advance(time.Second)
		if builds != b0 {
			t.Errorf("focused %v: view built %d times while the icon spun, want 0", focused, builds-b0)
		}
		want := loopFPS
		if !focused {
			want = loopFPSBackground
		}
		if n := tt.rt.partPaints - pp0; n < want-2 || n > want+2 {
			t.Errorf("focused %v: the spinner painted alone %d times in a second, want about %d", focused, n, want)
		}
		tt.Advance(123 * time.Millisecond)
		if bytes.Equal(i0, cropRectRGBA(tt.Image(), r, 1)) {
			t.Errorf("focused %v: the icon did not turn", focused)
		}
		if !bytes.Equal(s0, cropRectRGBA(tt.Image(), s, 1)) {
			t.Errorf("focused %v: the still text changed", focused)
		}
	}
}

// TestSpinningPaintsAsRotateSpin: at the same moments, an icon spinning as
// it paints shows the pixels Rotate(Spin) built shows, in a window and in a
// layer kept by Cache, and of a host's spin (SpinningOf) as of its own.
func TestSpinningPaintsAsRotateSpin(t *testing.T) {
	bg, fg := Hex("#18181b"), Hex("#f4f4f5")
	for _, cached := range []bool{false, true} {
		show := false
		mk := func(paint bool) *Tester {
			return NewTester(func(c *Context) {
				Column(c).Fill().Background(bg).Padding(8).Gap(8).Children(func() {
					if !show {
						return
					}
					host := Row(c.Key("host")).Gap(8).Background(bg)
					if cached {
						host.Cache()
					}
					host.Children(func() {
						own := Icon(c.Key("own"), spinTestSVG).Size(16, 16).Label("own").TextColor(fg).TransformOrigin(.5, .5)
						of := Icon(c.Key("of"), spinTestSVG).Size(20, 20).Label("of").TextColor(fg)
						if paint {
							own.Spinning("spin", 900*time.Millisecond)
							of.SpinningOf(host, "hspin", time.Second)
						} else {
							own.Rotate(own.Spin("spin", 900*time.Millisecond))
							of.Rotate(host.Spin("hspin", time.Second))
						}
					})
				})
			}, 200, 80)
		}
		built, painted := mk(false), mk(true)
		painted.now = built.now
		show = true
		built.Frame()
		painted.Frame()
		for i := range 90 {
			for _, l := range []string{"own", "of"} {
				r, ok := built.Find(l)
				if !ok {
					t.Fatalf("no %s", l)
				}
				if !bytes.Equal(cropRectRGBA(built.Image(), r, 4), cropRectRGBA(painted.Image(), r, 4)) {
					t.Fatalf("cached %v: %s at step %d (%v): Spinning paints otherwise than Rotate(Spin)", cached, l, i, built.Now().Sub(painted.Now()))
				}
			}
			built.Advance(11 * time.Millisecond)
			painted.Advance(11 * time.Millisecond)
		}
	}
}

// TestSpinningReduceMotion: under reduced motion a spinning icon stands
// still, as Spin's, and asks for no frames.
func TestSpinningReduceMotion(t *testing.T) {
	builds := 0
	tt := NewTester(func(c *Context) {
		builds++
		Icon(c, spinTestSVG).Size(16, 16).Label("spin").Spinning("spin", time.Second)
	}, 100, 40)
	tt.SetPreferences(Preferences{ReduceMotion: true})
	tt.Frame()
	r, _ := tt.Find("spin")
	i0 := cropRectRGBA(tt.Image(), r, 1)
	tt.Advance(50 * time.Millisecond)
	if tt.FramePending() {
		t.Error("a still spinner asks for frames")
	}
	tt.Advance(400 * time.Millisecond)
	if !bytes.Equal(i0, cropRectRGBA(tt.Image(), r, 1)) {
		t.Error("a spinner turned under reduced motion")
	}
}

// TestPaintSpinDraw: a Draw callback turning with PaintSpin repaints
// alone, and gives the angle Spin gives at the same moment.
func TestPaintSpinDraw(t *testing.T) {
	builds := 0
	var built, painted float32
	var start time.Time
	tt := NewTester(func(c *Context) {
		builds++
		if start.IsZero() {
			start = c.Now() // when the spin starts
		}
		b := Box(c.Key("b")).Size(10, 10)
		spin := b.PaintSpin("spin", time.Second)
		b.Draw(func(p *Painter, r Rect) { painted = spin(p) })
	}, 100, 40)
	tt.SetRefreshRate(120)
	tt.Frame()
	b0 := builds
	tt.Advance(437 * time.Millisecond)
	if builds != b0 {
		t.Errorf("view built %d times while a Draw spun, want 0", builds-b0)
	}
	tick := time.Second / loopFPS
	now := tt.Now()
	at := now.Add(-time.Duration(now.UnixNano() % int64(tick))) // the grid's last frame
	built = float32(at.Sub(start)%time.Second) / float32(time.Second) * 360
	if painted != built {
		t.Errorf("PaintSpin gave %v at the last frame, Spin %v", painted, built)
	}
}

// TestPaintLoopPulsesAsLoop: a lone box and icon fading by PaintLoop read
// in PaintAlpha show, at the same moments, the pixels Opacity of Loop
// built shows, in a window and in a layer kept by Cache, and the view is
// not built while they fade.
func TestPaintLoopPulsesAsLoop(t *testing.T) {
	bg, fg := Hex("#18181b"), Hex("#f4f4f5")
	pulse := func(t float32) float32 { return 0.6 + 0.4*float32(t*t) }
	for _, cached := range []bool{false, true} {
		show, builds := false, 0
		mk := func(paint bool) *Tester {
			return NewTester(func(c *Context) {
				if paint {
					builds++
				}
				Column(c).Fill().Background(bg).Padding(8).Gap(8).Children(func() {
					if !show {
						return
					}
					host := Row(c.Key("host")).Gap(8).Background(bg)
					if cached {
						host.Cache()
					}
					host.Children(func() {
						box := Box(c.Key("box")).Size(12, 12).Radius(3).Label("box").Background(fg)
						ic := Icon(c.Key("ic"), spinTestSVG).Size(16, 16).Label("ic").TextColor(fg)
						for _, e := range []Element{box, ic} {
							if paint {
								l := e.PaintLoop("pulse", 700*time.Millisecond, Linear)
								e.PaintAlpha(func(p *Painter) float32 { return pulse(l(p)) })
							} else {
								e.Opacity(pulse(e.Loop("pulse", 700*time.Millisecond, Linear)))
							}
						}
					})
				})
			}, 200, 80)
		}
		built, painted := mk(false), mk(true)
		painted.now = built.now
		show = true
		built.Frame()
		painted.Frame()
		b0 := builds
		for i := range 90 {
			for _, l := range []string{"box", "ic"} {
				r, ok := built.Find(l)
				if !ok {
					t.Fatalf("no %s", l)
				}
				if !bytes.Equal(cropRectRGBA(built.Image(), r, 2), cropRectRGBA(painted.Image(), r, 2)) {
					t.Fatalf("cached %v: %s at step %d: PaintAlpha of PaintLoop paints otherwise than Opacity of Loop", cached, l, i)
				}
			}
			built.Advance(11 * time.Millisecond)
			painted.Advance(11 * time.Millisecond)
		}
		if builds != b0 {
			t.Errorf("cached %v: view built %d times while it faded as it painted, want 0", cached, builds-b0)
		}
	}
}
