package app

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"testing"

	"github.com/egoist/mygo/ui"
)

func makeTestJPEG(t *testing.T, w, h int, c color.RGBA) []byte {
	t.Helper()
	im := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			im.SetRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, im, &jpeg.Options{Quality: 80}); err != nil {
		t.Fatalf("jpeg.Encode: %v", err)
	}
	return buf.Bytes()
}

func TestHdtStillReusesBitmap(t *testing.T) {
	var img ui.ImageSource
	var seq uint64
	var w, h float32

	j1 := makeTestJPEG(t, 64, 48, color.RGBA{R: 200, G: 20, B: 20, A: 255})
	hdtStill(&img, &seq, &w, &h, j1, 1)
	bmp1, ok := img.(*ui.Bitmap)
	if !ok || bmp1 == nil {
		t.Fatalf("expected *ui.Bitmap after frame 1, got %T", img)
	}
	if w != 64 || h != 48 || seq != 1 {
		t.Fatalf("frame 1 got (%v, %v, seq=%d), want (64, 48, 1)", w, h, seq)
	}

	// Same-dimension JPEG frame must update the existing *ui.Bitmap in place
	// rather than allocating a new bitmap / GPU texture ID.
	j2 := makeTestJPEG(t, 64, 48, color.RGBA{R: 20, G: 200, B: 20, A: 255})
	hdtStill(&img, &seq, &w, &h, j2, 2)
	bmp2, ok := img.(*ui.Bitmap)
	if !ok || bmp2 != bmp1 {
		t.Fatalf("expected same *ui.Bitmap pointer on frame 2, got %p vs %p", bmp2, bmp1)
	}
	if w != 64 || h != 48 || seq != 2 {
		t.Fatalf("frame 2 got (%v, %v, seq=%d), want (64, 48, 2)", w, h, seq)
	}

	// Resolution change must still reuse the same *ui.Bitmap and update size.
	j3 := makeTestJPEG(t, 96, 64, color.RGBA{R: 20, G: 20, B: 200, A: 255})
	hdtStill(&img, &seq, &w, &h, j3, 3)
	bmp3, ok := img.(*ui.Bitmap)
	if !ok || bmp3 != bmp1 {
		t.Fatalf("expected same *ui.Bitmap pointer on frame 3, got %p vs %p", bmp3, bmp1)
	}
	if w != 96 || h != 64 || seq != 3 {
		t.Fatalf("frame 3 got (%v, %v, seq=%d), want (96, 64, 3)", w, h, seq)
	}
}
