//go:build linux && (amd64 || arm64)

package linux

import "testing"

func TestCairoToRGBA(t *testing.T) {
	// Two pixels a row and a padded stride: B, G, R, A in memory.
	buf := []byte{
		1, 2, 3, 4, 5, 6, 7, 8, 0, 0, 0, 0,
		9, 10, 11, 12, 13, 14, 15, 16, 0, 0, 0, 0,
	}
	img := cairoToRGBA(buf, 2, 2, 12, false)
	want := []byte{3, 2, 1, 4, 7, 6, 5, 8, 11, 10, 9, 12, 15, 14, 13, 16}
	if string(img.Pix) != string(want) {
		t.Fatalf("argb32 %v", img.Pix)
	}
	img = cairoToRGBA(buf, 2, 2, 12, true)
	if img.Pix[3] != 0xff || img.Pix[15] != 0xff || img.Pix[0] != 3 {
		t.Fatalf("rgb24 %v", img.Pix)
	}
}
