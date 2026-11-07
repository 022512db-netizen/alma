package ui

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"
)

// TestReleasePixelsOnUpload: the bitmap keeps its pixels until a renderer
// uploads them, drops them then, and decodes them again when needed.
func TestReleasePixelsOnUpload(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 4, 3))
	src.Set(1, 1, color.RGBA{255, 0, 0, 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, src); err != nil {
		t.Fatal(err)
	}
	b, err := DecodeBitmap(buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	b.ReleasePixelsOnUpload()
	if b.img.Pix == nil {
		t.Fatal("pixels dropped before the first upload")
	}
	before := append([]byte(nil), b.img.Pix...)
	b.img.Uploaded()
	if b.img.Pix != nil {
		t.Fatal("pixels kept after the upload")
	}
	if got := b.img.Pixels(); !bytes.Equal(got, before) {
		t.Fatalf("restored pixels differ: %v, want %v", got, before)
	}
	n := NewBitmap(src)
	n.ReleasePixelsOnUpload()
	n.img.Uploaded()
	if n.img.Pix == nil {
		t.Fatal("NewBitmap's pixels dropped: nothing to restore them from")
	}
}
