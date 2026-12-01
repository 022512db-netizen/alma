package main

import (
	"bytes"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

// The Windows icon is the tile itself: no margin left around it.
func TestW11TightIcon(t *testing.T) {
	dir := t.TempDir()
	out, err := w11TightIcon(filepath.Join("..", "..", "resources", "icon.png"), dir)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(out)
	img, err := png.Decode(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	r := img.Bounds()
	if r.Dx() != r.Dy() || r.Dx() < 400 || r.Dx() > 420 {
		t.Fatalf("size %v, want the ~412px tile", r)
	}
	// The tile reaches the edges: the middle of each side is opaque.
	for _, p := range [][2]int{{r.Dx() / 2, 1}, {r.Dx() / 2, r.Dy() - 2}, {1, r.Dy() / 2}, {r.Dx() - 2, r.Dy() / 2}} {
		if _, _, _, a := img.At(p[0], p[1]).RGBA(); a < 0xc000 {
			t.Errorf("edge %v alpha %x: margin left", p, a)
		}
	}
}
