//go:build darwin

package herdr

import "testing"

func TestSlSCSizeKeepsShape(t *testing.T) {
	for _, c := range []struct {
		w, h       float64
		cols, rows int
	}{
		{960, 600, 16, 10},  // a Mac's landscape screen
		{764, 1356, 16, 28}, // a phone's display
		{4000, 100, 16, 4},  // never fewer than 4 rows
		{100, 4000, 16, 64}, // nor more than 64
	} {
		if cols, rows := slSCSize(c.w, c.h); cols != c.cols || rows != c.rows {
			t.Errorf("slSCSize(%v, %v) = %d×%d, want %d×%d", c.w, c.h, cols, rows, c.cols, c.rows)
		}
	}
}

func TestSlBoxDownAverages(t *testing.T) {
	// 2×2 blocks of a 4×2 picture: a black and white block, then a grey one.
	px := []byte{
		0, 0, 0, 255, 255, 255, 255, 255, 100, 100, 100, 255, 100, 100, 100, 255,
		255, 255, 255, 255, 0, 0, 0, 255, 100, 100, 100, 255, 100, 100, 100, 255,
	}
	got := slBoxDown(px, 4, 2, 2)
	want := []byte{127, 127, 127, 255, 100, 100, 100, 255}
	if string(got) != string(want) {
		t.Fatalf("slBoxDown = %v, want %v", got, want)
	}
}

func TestSlMeanDiffTellsAnotherScreen(t *testing.T) {
	same := []byte{10, 20, 30, 255, 200, 200, 200, 255}
	near := []byte{12, 18, 33, 255, 196, 203, 200, 255}
	if d := slMeanDiff(same, near); d > slSCLimit {
		t.Errorf("the same screen read twice differs by %d, over the limit %d", d, slSCLimit)
	}
	// The main display's picture letterboxed into a phone's shape: black
	// bars where the phone's display shows a bright window.
	other := []byte{0, 0, 0, 255, 0, 0, 0, 255}
	if d := slMeanDiff(same, other); d <= slSCLimit {
		t.Errorf("another screen differs by only %d, within the limit %d", d, slSCLimit)
	}
	if d := slMeanDiff(same, same[:4]); d != 255 {
		t.Errorf("pictures of different sizes differ by %d, want 255", d)
	}
}
