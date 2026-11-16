package app

import "testing"

// The buttons follow the balls at any ui zoom: at fontSize 16 (zoom 16/13)
// the balls' centres are 16.25 x zoom apart, and so must the buttons be.
func TestTLFramesFollowZoom(t *testing.T) {
	for _, z := range []float32{1, 16.0 / 13, 2} {
		fr := tlFrames(z)
		s := float64(z)
		for i, f := range fr {
			cx := f.X + f.Width/2
			want := (tlLeft + float64(i)*(tlBall+tlGap) + tlBall/2) * s
			if d := cx - want; d > 0.01 || d < -0.01 {
				t.Fatalf("zoom %v ball %d: centre %v, want %v", z, i, cx, want)
			}
			if wy := (tlTop + tlBall/2) * s; f.Y+f.Height/2-wy > 0.01 || wy-(f.Y+f.Height/2) > 0.01 {
				t.Fatalf("zoom %v ball %d: y centre %v, want %v", z, i, f.Y+f.Height/2, wy)
			}
		}
	}
	if fr := tlFrames(0); fr[0].Width != tlBall {
		t.Fatalf("zoom 0 should fall back to 1, got width %v", fr[0].Width)
	}
}
