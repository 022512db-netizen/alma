package app

import "testing"

// TestW5ResCols: a lone end card keeps a column's width; it does not
// stretch across a wide chat with its arrow stranded at the far edge.
func TestW5ResCols(t *testing.T) {
	for _, tc := range []struct {
		w    float32
		want int
	}{{0, 1}, {280, 1}, {606, 1}, {613, 2}, {720, 2}, {1165, 3}, {1400, 4}} {
		if got := w5ResCols(tc.w); got != tc.want {
			t.Errorf("w5ResCols(%v) = %d, want %d", tc.w, got, tc.want)
		}
	}
}
