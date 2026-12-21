package ui

import (
	"image"
	"image/color"
	"testing"
)

// TestBitmapFitted: a bitmap shown small is drawn from a copy exactly
// the size it shows, of premultiplied colors, kept while that size and
// picture stay (alongside a few other sizes it shows at), and redone in
// place when the picture changes (alma patch).
func TestBitmapFitted(t *testing.T) {
	src := image.NewNRGBA(image.Rect(0, 0, 512, 512))
	for i := 0; i < 512; i++ {
		src.SetNRGBA(i, i, color.NRGBA{255, 255, 255, 255}) // a thin line
		src.SetNRGBA(i, 511-i, color.NRGBA{255, 40, 40, 90})
	}
	b := NewBitmap(src)
	f := b.fitted(36, 36)
	if f == nil || f.W != 36 || f.H != 36 {
		t.Fatalf("fitted(36, 36) = %+v", f)
	}
	lit := 0
	for i := 0; i < len(f.Pix); i += 4 {
		a := f.Pix[i+3]
		if f.Pix[i] > a || f.Pix[i+1] > a || f.Pix[i+2] > a {
			t.Fatalf("pixel %d: %v is not premultiplied", i/4, f.Pix[i:i+4])
		}
		if a > 0 {
			lit++
		}
	}
	if lit < 36 {
		t.Fatalf("the lines vanished: %d pixels show", lit)
	}
	if b.fitted(36, 36) != f {
		t.Fatal("the same size made the copy again")
	}
	b.Update(src)
	if g := b.fitted(36, 36); g != f || !b.fits[0].fresh {
		t.Fatal("an Update did not redo the copy in place")
	}
	g := b.fitted(20, 20)
	if g == nil || g.W != 20 {
		t.Fatalf("fitted(20, 20) = %+v", g)
	}
	// Shown at both sizes in turn, each copy is kept.
	if b.fitted(36, 36) != f || b.fitted(20, 20) != g {
		t.Fatal("showing it at another size made a copy again")
	}
	// Past fitKeep sizes, the one shown longest ago goes.
	for i := range fitKeep {
		b.fitted(30+i, 30+i)
	}
	if len(b.fits) != fitKeep || b.fitted(20, 20) == g {
		t.Fatalf("kept %d copies, the oldest among them", len(b.fits))
	}
	// An Update redoes a kept copy in place.
	h := b.fitted(31, 31)
	b.Update(src)
	if b.fits[0].fresh || b.fitted(31, 31) != h || !b.fits[0].fresh {
		t.Fatal("an Update did not redo a kept copy in place")
	}
	if b.fitted(512, 512) != nil || b.fitted(fitMax+1, fitMax+1) != nil {
		t.Fatal("a bitmap not shown smaller, or shown large, got a copy")
	}
}
