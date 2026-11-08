package app

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"

	"github.com/egoist/mygo/ui"
)

// A chat picture is shrunk to the pixels it's drawn at, not to the gallery's
// 480 px tile (which a 260-DIP-tall wide screenshot blew up and blurred).
func TestGwShrinkFitsBox(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 3096, 1042))
	for y := 0; y < 1042; y++ {
		for x := 0; x < 3096; x++ {
			if (x+y)%2 == 0 {
				img.Set(x, y, color.White)
			} else {
				img.Set(x, y, color.Black)
			}
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		maxW, maxH int
		w, h       float32
	}{
		{hdcImgMaxPx, 520, 1545, 520}, // chat: bounded by height at 2x
		{gwThumbPx, 0, 480, 162},      // gallery tile: as before
		{4000, 2000, 3096, 1042},      // smaller than the box: untouched
	} {
		src, nw, nh, err := gwShrink(buf.Bytes(), tc.maxW, tc.maxH)
		if err != nil {
			t.Fatal(err)
		}
		if nw != 3096 || nh != 1042 {
			t.Fatalf("natural size %vx%v", nw, nh)
		}
		if w, h := ui.ImageSize(src); w != tc.w || h != tc.h {
			t.Errorf("box %dx%d: got %vx%v px, want %vx%v", tc.maxW, tc.maxH, w, h, tc.w, tc.h)
		}
	}
}
