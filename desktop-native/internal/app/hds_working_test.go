package app

import (
	"math"
	"testing"
)

// The light goes round with no jump: the end of one pass is the start of
// the next, each step of the clock moves every dot only a little, and the
// band is always somewhere in the matrix or just leaving it.
func TestHdsWorkingLevels(t *testing.T) {
	first, last := hdsWorkingLevels(0), hdsWorkingLevels(.99999)
	for i := range first {
		if math.Abs(float64(first[i]-last[i])) > 1e-3 {
			t.Fatalf("dot %d jumps at the wrap: %.3f → %.3f", i, last[i], first[i])
		}
	}
	const steps = 40 // a 1.6s pass on the 25 fps clock
	prev := hdsWorkingLevels(0)
	for s := 1; s <= steps; s++ {
		lv := hdsWorkingLevels(float32(s) / steps)
		var top float32
		for i, v := range lv {
			if d := math.Abs(float64(v - prev[i])); d > .45 {
				t.Errorf("step %d: dot %d moves %.2f in one tick", s, i, d)
			}
			top = max(top, v)
		}
		if top < .2 {
			t.Errorf("step %d: the matrix is dark (brightest %.2f)", s, top)
		}
		prev = lv
	}
	// Top-left lights before bottom-right.
	lv := hdsWorkingLevels(1.0 / 7)
	if lv[0] <= lv[8] {
		t.Errorf("at the start of a pass the top-left dot (%.2f) should outshine the bottom-right (%.2f)", lv[0], lv[8])
	}
}
