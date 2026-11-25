package app

import (
	"bytes"
	"image"
	"image/jpeg"
	"testing"

	"github.com/egoist/mygo"
)

func TestSlxRegion(t *testing.T) {
	id := func(v int64) *int64 { return &v }
	ds := []mygo.Display{
		{ID: 0, Primary: true, ScaleFactor: 1, Bounds: mygo.Rectangle{X: 0, Y: 0, Width: 1920, Height: 1080}},
		{ID: 1, ScaleFactor: 1, Bounds: mygo.Rectangle{X: 1920, Y: 0, Width: 1280, Height: 1024}},
	}
	hidpi := []mygo.Display{{ID: 0, Primary: true, ScaleFactor: 2, Bounds: mygo.Rectangle{X: 0, Y: 0, Width: 1280, Height: 800}}}
	cases := []struct {
		name         string
		ds           []mygo.Display
		id           *int64
		rootW, rootH int
		want         slxRect
	}{
		{"primary", ds, nil, 3200, 1080, slxRect{0, 0, 1920, 1080}},
		{"second", ds, id(1), 3200, 1080, slxRect{1920, 0, 1280, 1024}},
		{"gone: primary", ds, id(7), 3200, 1080, slxRect{0, 0, 1920, 1080}},
		{"no displays: the root", nil, nil, 1024, 768, slxRect{0, 0, 1024, 768}},
		{"device pixels", hidpi, nil, 2560, 1600, slxRect{0, 0, 2560, 1600}},
		{"clipped to the root", ds, id(1), 3000, 1000, slxRect{1920, 0, 1080, 1000}},
	}
	for _, c := range cases {
		got, err := slxRegion(c.ds, c.id, c.rootW, c.rootH)
		if err != nil || got != c.want {
			t.Errorf("%s: %+v, %v; want %+v", c.name, got, err, c.want)
		}
	}
	if _, err := slxRegion(ds, id(1), 1920, 1080); err == nil {
		t.Error("a display outside the root: no error")
	}
	if _, err := slxRegion(nil, nil, 0, 0); err == nil {
		t.Error("no root: no error")
	}
}

func TestSlxToRGBA(t *testing.T) {
	// BGRx (LSBFirst, 24-bit depth in 32 bits), with padding at each line's end.
	bgrx := []byte{
		0x10, 0x20, 0x30, 0x00, 0xff, 0x00, 0x00, 0x00, 0xee, 0xee,
		0x00, 0xff, 0x00, 0x00, 0x00, 0x00, 0xff, 0x00, 0xee, 0xee,
	}
	img, err := slxToRGBA(bgrx, slxFormat{Width: 2, Height: 2, BytesPerLine: 10, BitsPerPixel: 32, Red: 0xff0000, Green: 0xff00, Blue: 0xff})
	if err != nil {
		t.Fatal(err)
	}
	want := []byte{0x30, 0x20, 0x10, 255, 0, 0, 0xff, 255, 0, 0xff, 0, 255, 0xff, 0, 0, 255}
	if !bytes.Equal(img.Pix, want) {
		t.Errorf("BGRx: %x, want %x", img.Pix, want)
	}

	// The same through the slow path: big-endian xRGB.
	msb := []byte{0x00, 0x30, 0x20, 0x10}
	img, err = slxToRGBA(msb, slxFormat{Width: 1, Height: 1, BytesPerLine: 4, BitsPerPixel: 32, MSBFirst: true, Red: 0xff0000, Green: 0xff00, Blue: 0xff})
	if err != nil || !bytes.Equal(img.Pix, []byte{0x30, 0x20, 0x10, 255}) {
		t.Errorf("MSBFirst: %x, %v", img.Pix, err)
	}

	// RGB565 (xrdp's 16-bit sessions): white, pure red, pure blue.
	rgb565 := []byte{0xff, 0xff, 0x00, 0xf8, 0x1f, 0x00}
	img, err = slxToRGBA(rgb565, slxFormat{Width: 3, Height: 1, BytesPerLine: 6, BitsPerPixel: 16, Red: 0xf800, Green: 0x07e0, Blue: 0x001f})
	if err != nil || !bytes.Equal(img.Pix, []byte{255, 255, 255, 255, 255, 0, 0, 255, 0, 0, 255, 255}) {
		t.Errorf("RGB565: %v, %v", img.Pix, err)
	}

	if _, err := slxToRGBA(bgrx, slxFormat{Width: 2, Height: 3, BytesPerLine: 10, BitsPerPixel: 32}); err == nil {
		t.Error("short data: no error")
	}
	if _, err := slxToRGBA(bgrx, slxFormat{Width: 2, Height: 1, BytesPerLine: 10, BitsPerPixel: 1}); err == nil {
		t.Error("1-bit pixels: no error")
	}
}

func TestSlxDrawCursor(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	for i := range img.Pix {
		img.Pix[i] = 100
	}
	// A 2×2 cursor at (101, 201) on the root, in a region from (100, 200):
	// opaque red, transparent, half-covering white (premultiplied), opaque blue.
	c := slxCursor{X: 101, Y: 201, W: 2, H: 2, Pixels: []uint32{0xffff0000, 0, 0x80808080, 0xff0000ff}}
	slxDrawCursor(img, c, slxRect{X: 100, Y: 200, W: 4, H: 4}, 1)
	at := func(x, y int) [3]uint8 {
		o := img.PixOffset(x, y)
		return [3]uint8{img.Pix[o], img.Pix[o+1], img.Pix[o+2]}
	}
	for _, c := range []struct {
		x, y int
		want [3]uint8
	}{
		{0, 0, [3]uint8{100, 100, 100}},
		{1, 1, [3]uint8{255, 0, 0}},
		{2, 1, [3]uint8{100, 100, 100}},
		{1, 2, [3]uint8{128 + 50, 128 + 50, 128 + 50}},
		{2, 2, [3]uint8{0, 0, 255}},
		{3, 3, [3]uint8{100, 100, 100}},
	} {
		if got := at(c.x, c.y); got != c.want {
			t.Errorf("(%d,%d) = %v, want %v", c.x, c.y, got, c.want)
		}
	}
	// Partly off the picture: no panic, the part on it drawn.
	slxDrawCursor(img, slxCursor{X: 98, Y: 198, W: 3, H: 3, Pixels: make([]uint32, 9)}, slxRect{X: 100, Y: 200, W: 4, H: 4}, 1)
	slxDrawCursor(img, slxCursor{X: 102, Y: 202, W: 4, H: 4, Pixels: []uint32{0xff00ff00, 0xff00ff00, 0xff00ff00, 0xff00ff00, 0xff00ff00, 0xff00ff00, 0xff00ff00, 0xff00ff00, 0xff00ff00, 0xff00ff00, 0xff00ff00, 0xff00ff00, 0xff00ff00, 0xff00ff00, 0xff00ff00, 0xff00ff00}}, slxRect{X: 100, Y: 200, W: 4, H: 4}, 1)
	if got := at(3, 3); got != [3]uint8{0, 255, 0} {
		t.Errorf("clipped cursor: %v", got)
	}
	// Scaled with a picture half the region's size.
	half := image.NewRGBA(image.Rect(0, 0, 2, 2))
	slxDrawCursor(half, slxCursor{X: 2, Y: 2, W: 2, H: 2, Pixels: []uint32{0xffffffff, 0xffffffff, 0xffffffff, 0xffffffff}}, slxRect{W: 4, H: 4}, 0.5)
	if o := half.PixOffset(1, 1); half.Pix[o] != 255 || half.Pix[0] != 0 {
		t.Errorf("scaled cursor: %v", half.Pix)
	}
}

func TestSlxEncode(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 1920, 1080))
	for _, c := range []struct {
		maxW, w, h int
	}{{0, 1920, 1080}, {1280, 1280, 720}, {4000, 1920, 1080}} {
		jpg, w, h, err := slxEncode(img, c.maxW, 0.55)
		if err != nil || w != c.w || h != c.h {
			t.Fatalf("maxW %d: %d×%d, %v", c.maxW, w, h, err)
		}
		cfg, err := jpeg.DecodeConfig(bytes.NewReader(jpg))
		if err != nil || cfg.Width != c.w || cfg.Height != c.h {
			t.Fatalf("maxW %d: the JPEG is %+v, %v", c.maxW, cfg, err)
		}
	}
}
