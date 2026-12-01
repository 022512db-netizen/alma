package theme

import "testing"

// Selected text shows on the window and on a bubble (Muted), light and
// dark: the highlight composited over each differs from it plainly.
func TestSelectionShowsOnBubbles(t *testing.T) {
	over := func(fg, bg [4]float64) [3]float64 {
		a := fg[3] / 255
		return [3]float64{fg[0]*a + bg[0]*(1-a), fg[1]*a + bg[1]*(1-a), fg[2]*a + bg[2]*(1-a)}
	}
	for _, dark := range []bool{false, true} {
		p := For(dark)
		sel := p.UI().Selection
		for name, bg := range map[string][4]float64{
			"background": {float64(p.Background.R), float64(p.Background.G), float64(p.Background.B), 255},
			"muted":      {float64(p.Muted.R), float64(p.Muted.G), float64(p.Muted.B), 255},
		} {
			c := over([4]float64{float64(sel.R), float64(sel.G), float64(sel.B), float64(sel.A)}, bg)
			d := 0.0
			for i := 0; i < 3; i++ {
				if x := c[i] - bg[i]; x < 0 {
					d -= x
				} else {
					d += x
				}
			}
			if d < 30 {
				t.Errorf("dark=%v: selection %v on %s %v is %.0f apart, too faint", dark, sel, name, bg, d)
			}
		}
	}
}
