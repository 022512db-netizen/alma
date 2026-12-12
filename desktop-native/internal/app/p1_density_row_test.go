package app

import "testing"

// TestP1DenRowKeepsLeftEdge: a denser or looser sidebar changes the rows'
// height and padding-block only; where a row starts and its icon's gap
// stay as compact has them (Discord: WuSix).
func TestP1DenRowKeepsLeftEdge(t *testing.T) {
	prev := polDensity.Load()
	defer func() {
		if prev != nil {
			polDensity.Store(prev)
		} else {
			polDensity.Store("")
		}
	}()
	polDensity.Store("compact")
	h0, ps0, py0, g0 := p1DenRow()
	lastH, lastPY := h0, py0
	for _, d := range []string{"comfortable", "spacious"} {
		polDensity.Store(d)
		h, ps, py, g := p1DenRow()
		if ps != ps0 || g != g0 {
			t.Fatalf("%s: start %v gap %v, want compact's %v %v", d, ps, g, ps0, g0)
		}
		if h <= lastH || py <= lastPY {
			t.Fatalf("%s: height %v padY %v should grow past %v %v", d, h, py, lastH, lastPY)
		}
		lastH, lastPY = h, py
	}
}
