//go:build !js

package herdr

import "testing"

// TestSlGridShare: the share of a picture that changed, from its grid of
// samples. A caret's blink or a clock's tick is a sliver of it (the sender
// takes those at a few a second), a scroll most of it; a picture of
// another size, or the first, counts as all changed.
func TestSlGridShare(t *testing.T) {
	const w, h = 1920, 1080
	flat := func(x, y int) byte { return 200 }
	var g slGrid
	if v := g.share(w, h, flat); v != 1 {
		t.Fatalf("first picture: %v", v)
	}
	if v := g.share(w, h, flat); v != 0 {
		t.Fatalf("same picture: %v", v)
	}
	// Dithering stays under the tolerance.
	if v := g.share(w, h, func(x, y int) byte { return 200 + byte((x+y)%3) }); v != 0 {
		t.Fatalf("dither: %v", v)
	}
	// A caret: 2 px wide, 20 px tall, at (500, 300); one grid sample or none.
	caret := func(x, y int) byte {
		if x >= 500 && x < 512 && y >= 300 && y < 320 {
			return 0
		}
		return 200
	}
	g.share(w, h, flat)
	if v := g.share(w, h, caret); v >= z4SmallChange {
		t.Fatalf("caret: %v, not a small change", v)
	}
	// A clock's digits, 80×24 px.
	g.share(w, h, flat)
	clock := func(x, y int) byte {
		if x >= 1800 && x < 1880 && y >= 4 && y < 28 {
			return 30
		}
		return 200
	}
	if v := g.share(w, h, clock); v <= 0 || v >= z4SmallChange {
		t.Fatalf("clock: %v", v)
	}
	// A scroll: every row moves.
	stripes := func(off int) func(x, y int) byte {
		return func(x, y int) byte { return byte(((y + off) / 7 % 2) * 180) }
	}
	g.share(w, h, stripes(0))
	if v := g.share(w, h, stripes(20)); v < 0.3 {
		t.Fatalf("scroll: %v", v)
	}
	// A window dragged: a quarter of the screen.
	g.share(w, h, flat)
	if v := g.share(w, h, func(x, y int) byte {
		if x < w/2 && y < h/2 {
			return 90
		}
		return 200
	}); v < 0.24 || v > 0.26 {
		t.Fatalf("quarter: %v", v)
	}
	// Another size, then reset: all changed.
	if v := g.share(w/2, h/2, flat); v != 1 {
		t.Fatalf("new size: %v", v)
	}
	g.reset()
	if v := g.share(w/2, h/2, flat); v != 1 {
		t.Fatalf("after reset: %v", v)
	}
}
