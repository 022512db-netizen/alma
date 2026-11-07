package app

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"math"
	"testing"
)

// image-slices.test.ts (ecab774a).
func TestD1PlanImageSlices(t *testing.T) {
	eq := func(got []d1ImageSlice, want ...d1ImageSlice) {
		t.Helper()
		if len(got) != len(want) {
			t.Fatalf("got %+v, want %+v", got, want)
		}
		for i := range got {
			if got[i] != want[i] {
				t.Fatalf("got %+v, want %+v", got, want)
			}
		}
	}
	near := func(a, b float64) bool { return math.Abs(a-b) < 0.01 }
	eq(d1PlanImageSlices(4032, 3024), d1ImageSlice{SW: 4032, SH: 3024, Width: 1024, Height: 768})
	eq(d1PlanImageSlices(800, 600), d1ImageSlice{SW: 800, SH: 600, Width: 800, Height: 600})

	s := d1PlanImageSlices(1170, 10000)
	if len(s) < 2 || s[0].SY != 0 || !near(s[len(s)-1].SY+s[len(s)-1].SH, 10000) {
		t.Fatalf("long screenshot: %+v", s)
	}
	for i, x := range s {
		if x.Width != 1024 || x.Height != 1536 || x.SX != 0 || x.SW != 1170 {
			t.Fatalf("slice %d: %+v", i, x)
		}
		if i > 0 && !(x.SY < s[i-1].SY+s[i-1].SH) {
			t.Fatalf("slices %d/%d do not overlap", i-1, i)
		}
	}

	s = d1PlanImageSlices(9000, 800)
	if len(s) < 2 || !near(s[len(s)-1].SX+s[len(s)-1].SW, 9000) {
		t.Fatalf("panorama: %+v", s)
	}
	for _, x := range s {
		if x.Height != 800 || x.Width != 1536 || x.SY != 0 {
			t.Fatalf("panorama slice %+v", x)
		}
	}

	s = d1PlanImageSlices(1080, 60000)
	if len(s) != 8 || !near(s[7].SY+s[7].SH, 60000) || s[0].Width >= 1024 {
		t.Fatalf("very long: %+v", s)
	}

	if len(d1PlanImageSlices(1000, 1400)) != 1 {
		t.Fatal("moderately tall image sliced")
	}
	eq(d1PlanImageSlices(600, 1400), d1ImageSlice{SW: 600, SH: 1400, Width: 439, Height: 1024})
	if d1SliceName("shot.png", 1, 3) != "shot (2 of 3).jpg" || d1SliceName(".png", 0, 2) != "image (1 of 2).jpg" {
		t.Fatal("slice names")
	}
}

func TestD1CompressSlices(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 300, 4000))
	for y := 0; y < 4000; y++ {
		for x := 0; x < 300; x++ {
			img.Set(x, y, color.RGBA{uint8(y / 16), 0, 0, 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	parts, err := d1CompressSlices(buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	want := d1PlanImageSlices(300, 4000)
	if len(parts) != len(want) || len(parts) < 2 {
		t.Fatalf("%d parts, plan %d", len(parts), len(want))
	}
	for i, p := range parts {
		got, _, err := image.Decode(bytes.NewReader(p.JPEG))
		if err != nil {
			t.Fatal(err)
		}
		if b := got.Bounds(); b.Dx() != want[i].Width || b.Dy() != want[i].Height {
			t.Fatalf("part %d is %v, want %dx%d", i, b, want[i].Width, want[i].Height)
		}
		if p.Thumb == nil {
			t.Fatalf("part %d has no thumb", i)
		}
	}
}
