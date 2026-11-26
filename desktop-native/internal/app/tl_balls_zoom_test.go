package app

import "testing"

// The buttons follow the balls at any ui zoom: at fontSize 16 (zoom 16/13)
// the balls' centres are 16.25 x zoom apart, and so must the buttons be.
func TestTLFramesFollowZoom(t *testing.T) {
	for _, g := range []tlGeom{tlClassic, tlTahoe} {
		testTLFramesFollowZoom(t, g)
	}
}

func testTLFramesFollowZoom(t *testing.T, g tlGeom) {
	for _, z := range []float32{1, 16.0 / 13, 2} {
		fr := tlFrames(g, z)
		s := float64(z)
		for i, f := range fr {
			cx := f.X + f.Width/2
			want := (g.left + float64(i)*(g.ball+g.gap) + g.ball/2) * s
			if d := cx - want; d > 0.01 || d < -0.01 {
				t.Fatalf("zoom %v ball %d: centre %v, want %v", z, i, cx, want)
			}
			if wy := (g.top + g.ball/2) * s; f.Y+f.Height/2-wy > 0.01 || wy-(f.Y+f.Height/2) > 0.01 {
				t.Fatalf("zoom %v ball %d: y centre %v, want %v", z, i, f.Y+f.Height/2, wy)
			}
		}
	}
	if fr := tlFrames(g, 0); fr[0].Width != g.ball {
		t.Fatalf("zoom 0 should fall back to 1, got width %v", fr[0].Width)
	}
}

// From macOS 26 the balls are AppKit's size and spacing (14 across, 23
// apart), centred in the strip like WindowControls.tsx's, and as far from
// the left as from the top.
func TestTLTahoeGeometry(t *testing.T) {
	g := tlTahoe
	fr := tlFrames(g, 1)
	if fr[0].Width != 14 || fr[1].X-fr[0].X != 23 {
		t.Fatalf("size %v pitch %v, want 14 and 23", fr[0].Width, fr[1].X-fr[0].X)
	}
	if mid, strip := fr[0].Y+7, tlStripTop+tlStripH/2.0; mid != strip {
		t.Fatalf("centre %v, strip's %v", mid, strip)
	}
	if fr[0].X != fr[0].Y {
		t.Fatalf("left %v, top %v", fr[0].X, fr[0].Y)
	}
	if c := tlClassic; c.ball != 9.75 || c.end() != 58.5 {
		t.Fatalf("classic %+v ends at %v", c, c.end())
	}
}
