//go:build windows && (amd64 || arm64)

package windows

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"
)

func encodePNG(t *testing.T, img image.Image) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// A 32-pixel template in a 16-pixel slot is drawn white and averaged down,
// not left for Windows to drop every other pixel of.
func TestPrepareTrayImageShrinksAndWhitens(t *testing.T) {
	src := image.NewNRGBA(image.Rect(0, 0, 32, 32))
	for y := 0; y < 32; y++ {
		for x := 0; x < 32; x++ {
			switch {
			case x < 16:
				src.SetNRGBA(x, y, color.NRGBA{0, 0, 0, 255})
			case x < 18 && y%2 == 0:
				src.SetNRGBA(x, y, color.NRGBA{0, 0, 0, 255}) // a one-pixel stripe
			}
		}
	}
	out, err := prepareTrayImage(encodePNG(t, src), true, 16)
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(out))
	if err != nil {
		t.Fatal(err)
	}
	if b := img.Bounds(); b.Dx() != 16 || b.Dy() != 16 {
		t.Fatalf("size %v, want 16×16", b)
	}
	at := func(x, y int) color.NRGBA { return color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA) }
	if c := at(3, 5); c != (color.NRGBA{255, 255, 255, 255}) {
		t.Errorf("inside: %v, want opaque white", c)
	}
	if c := at(12, 5); c.A != 0 {
		t.Errorf("outside: %v, want clear", c)
	}
	// Columns 16–17, every other row: half of each 2×2 area is drawn.
	if c := at(8, 5); c.A < 120 || c.A > 135 || c.R != 255 {
		t.Errorf("stripe: %v, want white at about half alpha", c)
	}
}

func TestPrepareTrayImageKeepsASmallColourImage(t *testing.T) {
	data := encodePNG(t, image.NewNRGBA(image.Rect(0, 0, 16, 16)))
	out, err := prepareTrayImage(data, false, 20)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(out, data) {
		t.Error("an image that fits was encoded again")
	}
}

func TestPrepareTrayImageShrinksColorPortraitWithoutWhitening(t *testing.T) {
	src := image.NewNRGBA(image.Rect(0, 0, 40, 40))
	for y := range 40 {
		for x := range 40 {
			if x < 20 {
				src.SetNRGBA(x, y, color.NRGBA{0, 0, 0, 255}) // black hair
			} else {
				src.SetNRGBA(x, y, color.NRGBA{255, 255, 255, 255}) // white face
			}
		}
	}
	out, err := prepareTrayImage(encodePNG(t, src), false, 16)
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(out))
	if err != nil {
		t.Fatal(err)
	}
	if b := img.Bounds(); b.Dx() != 16 || b.Dy() != 16 {
		t.Fatalf("size %v, want 16×16", b)
	}
	at := func(x, y int) color.NRGBA { return color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA) }
	if c := at(3, 8); c != (color.NRGBA{0, 0, 0, 255}) {
		t.Errorf("dark side: %v, want opaque black", c)
	}
	if c := at(12, 8); c != (color.NRGBA{255, 255, 255, 255}) {
		t.Errorf("light side: %v, want opaque white", c)
	}
}

// An icon's number by its ID is one counted numbers never reach, and is
// positive as a signed int, as third-party trays read it (Discord:
// ShizukuRin).
func TestTrayNumberIsPositiveAndApartFromCountedOnes(t *testing.T) {
	for _, id := range []string{"alma", "", "x", "another tray"} {
		n := trayNumber(id)
		if int32(n) < 1<<30 {
			t.Errorf("trayNumber(%q) = %#x, want in [1<<30, 1<<31)", id, n)
		}
	}
	if trayNumber("alma") != trayNumber("alma") {
		t.Error("trayNumber is not stable")
	}
}
