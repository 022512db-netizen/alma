package ui

import (
	"image"
	"image/color"
	"math"
	"testing"

	"github.com/egoist/mygo/internal/scene"
)

// A picture scaled down by the painter's transform is drawn from a level
// as small as it shows, as one drawn small without a transform is: not
// sampled from all its pixels (alma patch, X: @enocxzlw).
func TestImageRegionScaledDownByTransformUsesLevel(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 1024, 1024))
	for i := range src.Pix {
		src.Pix[i] = uint8(i * 7)
	}
	b := NewBitmap(src)
	tt := NewTester(func(c *Context) {
		Box(c).Size(64, 64).Draw(func(pt *Painter, r Rect) {
			// 1024 shown at 48: about 21 times smaller.
			pt.Transform(Scaling(48.0/1024, 48.0/1024), r.X, r.Y, func() {
				pt.ImageRegion(b, Rect{X: r.X, Y: r.Y, W: 1024, H: 1024}, Rect{X: r.X, Y: r.Y, W: 1024, H: 1024}, ImageOptions{})
			})
		})
	}, 64, 64)
	tt.Frame()
	var img *scene.Image
	for i := range tt.h.last.Ops {
		if op := &tt.h.last.Ops[i]; op.Kind == scene.OpImage {
			img = op.Image
		}
	}
	if img == nil {
		t.Fatal("no image drawn")
	}
	// log2(21) floors to 4 halvings: 64px, at least 48.
	if img.W != 64 || img.H != 64 {
		t.Fatalf("drawn from a %dx%d picture, want the 64x64 level", img.W, img.H)
	}
}

// FillCircle's disc is where it is, to the fraction of a pixel, and its
// size, at 1x and 1.25x: Fill would snap a 1.3px dot to 1 or 2 pixels.
func TestFillCircleIsNotSnapped(t *testing.T) {
	for _, s := range []float32{1, 1.25} {
		tt := NewTester(func(c *Context) {
			Box(c).Size(20, 20).Draw(func(pt *Painter, r Rect) {
				pt.Fill(r, RGB(255, 255, 255), 0)
				pt.FillCircle(r.X+5.3, r.Y+7.6, 0.65, RGB(0, 0, 0))
			})
		}, 20, 20)
		tt.SetScale(s)
		tt.Frame()
		var got *scene.Op
		for i := range tt.h.last.Ops {
			if op := &tt.h.last.Ops[i]; op.Kind == scene.OpFill {
				got = op
			}
		}
		if got == nil {
			t.Fatalf("%gx: no fill", s)
		}
		if x, y := got.Rect.X+got.Rect.W/2, got.Rect.Y+got.Rect.H/2; abs32(x-5.3*s) > 1e-3 || abs32(y-7.6*s) > 1e-3 || abs32(got.Rect.W-2*got.Radii[0]) > 1e-3 {
			t.Fatalf("%gx: disc %+v radius %v, want it round about (%v, %v)", s, got.Rect, got.Radii[0], 5.3*s, 7.6*s)
		}
		// And it shows as dark as it is: none dropped, none doubled.
		var ink float64
		im := tt.Image()
		for y := 0; y < im.Bounds().Dy(); y++ {
			for x := 0; x < im.Bounds().Dx(); x++ {
				ink += float64(255-color.RGBAModel.Convert(im.At(x, y)).(color.RGBA).G) / 255
			}
		}
		area := 3.14159 * 0.65 * 0.65 * float64(s*s)
		if ink < area*0.8 || ink > area*1.2 {
			t.Fatalf("%gx: %.2f pixels of ink, want about %.2f", s, ink, area)
		}
	}
}

// A disc drawn by inkRadius lays down π r² of ink, small or large,
// summed over pixel centres as a fill shades them.
func TestInkRadiusConservesInk(t *testing.T) {
	for _, r := range []float32{0.15, 0.3, 0.5, 0.6, 0.9, 1.5, 3} {
		rr, k := inkRadius(r)
		var ink float64
		// A disc off the grid, its shading summed finely enough to be the
		// integral: 16 samples a pixel each way.
		const n = 16
		for y := -6 * n; y < 6*n; y++ {
			for x := -6 * n; x < 6*n; x++ {
				px, py := (float64(x)+0.5)/n, (float64(y)+0.5)/n
				d := float32(math.Hypot(px, py)) - rr
				ink += float64(k*min(max(0.5-d, 0), 1)) / (n * n)
			}
		}
		want := math.Pi * float64(r*r)
		if math.Abs(ink-want) > 0.02*want+0.002 {
			t.Fatalf("r %v: ink %.4f, want %.4f", r, ink, want)
		}
	}
}
