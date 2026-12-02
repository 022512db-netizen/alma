package app

import "testing"

func TestCcwExtra(t *testing.T) {
	for _, c := range []struct {
		w, maxW, l, r, el, er float32
	}{
		{1600, 0, 9.75, 51, 0, 0},     // full
		{800, 880, 9.75, 51, 0, 0},    // already fits
		{1600, 880, 10, 50, 350, 310}, // centred: content 360..1240
		{1000, 880, 10, 100, 50, 0},   // the rail's clearance is past the margin
		{0, 880, 10, 50, 0, 0},        // not laid out yet
	} {
		el, er := ccwExtra(c.w, c.maxW, c.l, c.r)
		if el != c.el || er != c.er {
			t.Errorf("ccwExtra(%v, %v, %v, %v) = %v, %v, want %v, %v", c.w, c.maxW, c.l, c.r, el, er, c.el, c.er)
		}
	}
}
