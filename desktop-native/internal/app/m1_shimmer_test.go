package app

import (
	"math"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/theme"
)

// The gradient the shimmer paints is .shimmer-text's at every point and
// phase: foreground at .45 + .495 of the band's cover, over the text alone
// when the box is wider; with the band off the text it is one and the same.
func TestM1ShimmerStops(t *testing.T) {
	fg := theme.Dark().Foreground
	value := func(stops []ui.GradientStop, x float32) float64 {
		a := func(s ui.GradientStop) float64 { return float64(s.Color.A) / float64(fg.A) }
		if x <= stops[0].At {
			return a(stops[0])
		}
		for i := 1; i < len(stops); i++ {
			if lo, hi := stops[i-1], stops[i]; x <= hi.At {
				return a(lo) + (a(hi)-a(lo))*float64((x-lo.At)/(hi.At-lo.At))
			}
		}
		return a(stops[len(stops)-1])
	}
	for _, over := range []float32{1, .3} {
		for ph := range 200 {
			tm := float32(ph) / 200
			stops := m1ShimmerStops(nil, fg, tm, over)
			for i := 1; i < len(stops); i++ {
				if stops[i].At < stops[i-1].At {
					t.Fatalf("t=%.3f over=%.1f: stops out of order: %v", tm, over, stops)
				}
			}
			for k := range 101 {
				x := float32(k) / 100 // across the text
				want := .45 + .495*float64(mpShimmerBand(x, tm))
				if got := value(stops, x*over); math.Abs(got-want) > .006 {
					t.Fatalf("t=%.3f over=%.1f x=%.2f: %.3f, want %.3f", tm, over, x, got, want)
				}
			}
		}
	}
	// 1.5 of the 1.75 widths the band travels it is on the text; past them
	// the gradient stays as it is.
	a, b := m1ShimmerStops(nil, fg, .87, 1), m1ShimmerStops(nil, fg, .99, 1)
	if len(a) != 2 || len(b) != 2 || a[0] != b[0] || a[1] != b[1] {
		t.Errorf("the band past the text: %v and %v, want the same two stops", a, b)
	}
}

// What moves in the window of an agent at work (the sidebar's dots, the
// shimmering label, a spinner) moves in the same frames, 30 a second.
func TestWorkingWindowPace(t *testing.T) {
	p := theme.Dark()
	paints := map[time.Time]bool{}
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Padding(8).Gap(8).Background(p.Background).Children(func() {
			hdsWorking(c, p.MutedForeground, 12)
			hdcShimmer(c, p, "shim", "Working…", 13)
			mrBrailleSpinner(c)
			ui.Box(c).Size(4, 4).DrawOver(func(pt *ui.Painter, _ ui.Rect) {
				paints[pt.Now()] = true
				pt.After(time.Hour) // a part: painted with every frame that only paints
			})
		})
	}, 200, 120)
	tt.SetRefreshRate(120)
	tt.Frame()
	tt.Advance(100 * time.Millisecond)
	clear(paints)
	tt.Advance(time.Second)
	if n := len(paints); n < 28 || n > 32 {
		t.Errorf("%d frames a second, want 30", n)
	}
}
