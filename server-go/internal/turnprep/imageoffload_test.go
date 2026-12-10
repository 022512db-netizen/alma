package turnprep

import (
	"math"
	"testing"
)

// ImageOffloadAt mirrors imageOffload.ts's imageOffloadAt.
func TestImageOffloadAt(t *testing.T) {
	for _, c := range []struct {
		in   any
		want int
	}{
		{nil, 16}, {"20", 16}, {math.NaN(), 16}, {math.Inf(1), 16}, {true, 16},
		{0.0, 0}, {-3.0, 0}, {1.0, 2}, {1.9, 2}, {10.7, 10}, {40.0, 40},
	} {
		if got := ImageOffloadAt(c.in); got != c.want {
			t.Errorf("ImageOffloadAt(%v) = %d, want %d", c.in, got, c.want)
		}
	}
}
