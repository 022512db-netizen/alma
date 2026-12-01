package main

import (
	"bytes"
	"image"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
)

// w11TightIcon writes the app icon cut to its tile for Windows and returns
// its path. resources/icon.png is drawn on macOS's icon grid, a tenth of
// the canvas left clear around the tile, and Windows draws the whole canvas
// in the taskbar, Start and Explorer: Alma came out a size smaller than the
// apps beside it (X, 2026-12-01: "the taskbar and tray icons are small").
// The tile's soft shadow goes with the margin.
func w11TightIcon(src, dir string) (string, error) {
	b, err := os.ReadFile(src)
	if err != nil {
		return "", err
	}
	tight, err := w11Tight(b)
	if err != nil {
		return "", err
	}
	out := filepath.Join(dir, "icon-windows.png")
	return out, os.WriteFile(out, tight, 0o644)
}

// w11Tight crops a PNG to the square around its opaque pixels (alpha over
// half), centred, so the shadow's faint rim does not count.
func w11Tight(b []byte) ([]byte, error) {
	img, err := png.Decode(bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	r := img.Bounds()
	box := image.Rectangle{}
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			if _, _, _, a := img.At(x, y).RGBA(); a > 0x8000 {
				box = box.Union(image.Rect(x, y, x+1, y+1))
			}
		}
	}
	if box.Empty() {
		return b, nil
	}
	side := max(box.Dx(), box.Dy())
	cx, cy := (box.Min.X+box.Max.X)/2, (box.Min.Y+box.Max.Y)/2
	sq := image.Rect(cx-side/2, cy-side/2, cx-side/2+side, cy-side/2+side)
	dst := image.NewNRGBA(image.Rect(0, 0, side, side))
	draw.Draw(dst, dst.Bounds(), img, sq.Min, draw.Src)
	// Clear what stayed of the shadow outside the tile.
	for i := 3; i < len(dst.Pix); i += 4 {
		if dst.Pix[i] <= 0x80 {
			dst.Pix[i-3], dst.Pix[i-2], dst.Pix[i-1], dst.Pix[i] = 0, 0, 0, 0
		}
	}
	var out bytes.Buffer
	if err := png.Encode(&out, dst); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}
