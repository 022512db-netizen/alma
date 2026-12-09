package ui

import "testing"

// A start bar hugs its edge, 1 from it, so a list that leaves a strip of
// 6.5 there (the sidebar's sbBarGutter) keeps its rows clear of it
// (Discord: zevin_zh). An end bar and a right-to-left one keep their 3.
func TestScrollBarsStartHugsTheEdge(t *testing.T) {
	box := Rect{10, 0, 200, 300}
	g := scrollBars(box, [4]float32{}, 200, 900, 0, 0, flagScrollY, 4, false, true, 0)
	if !g.vertical || g.v.X != 11 || g.v.X+g.v.W > box.X+6.5 {
		t.Fatalf("start bar at %v..%v, want 11 and clear of a 6.5 strip", g.v.X, g.v.X+g.v.W)
	}
	if g.vTrack.X != box.X {
		t.Fatalf("start track at %v, want the edge %v", g.vTrack.X, box.X)
	}
	if g := scrollBars(box, [4]float32{}, 200, 900, 0, 0, flagScrollY, 4, true, false, 0); g.v.X != 13 {
		t.Fatalf("right-to-left bar at %v, want 13", g.v.X)
	}
	if g := scrollBars(box, [4]float32{}, 200, 900, 0, 0, flagScrollY, 4, false, false, 0); g.v.X != box.X+box.W-4-3 {
		t.Fatalf("end bar at %v", g.v.X)
	}
}
