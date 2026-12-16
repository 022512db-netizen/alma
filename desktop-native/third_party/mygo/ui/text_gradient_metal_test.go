//go:build darwin

package ui

import (
	"image"
	"testing"

	"github.com/egoist/mygo/internal/gpu/metal"
)

func bgraToRGBA(pix []byte, w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for i := 0; i+3 < len(pix); i += 4 {
		img.Pix[i+0] = pix[i+2]
		img.Pix[i+1] = pix[i+1]
		img.Pix[i+2] = pix[i+0]
		img.Pix[i+3] = pix[i+3]
	}
	return img
}

func maxChromaIn(img *image.RGBA, r image.Rectangle) int {
	b := r.Intersect(img.Bounds())
	best := 0
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			c := img.RGBAAt(x, y)
			hi := max(int(c.R), max(int(c.G), int(c.B)))
			lo := min(int(c.R), min(int(c.G), int(c.B)))
			if d := hi - lo; d > best {
				best = d
			}
		}
	}
	return best
}

func maxLumaIn(img *image.RGBA, r image.Rectangle) float64 {
	b := r.Intersect(img.Bounds())
	best := 0.0
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			c := img.RGBAAt(x, y)
			l := (0.2126*float64(c.R) + 0.7152*float64(c.G) + 0.0722*float64(c.B)) / 255
			if l > best {
				best = l
			}
		}
	}
	return best
}

// TestTextLinearGradientMetalPreservesColorEmoji renders TextLinearGradient
// scenes through the real Metal GPU pipeline to verify that PaintLinearStops
// modulates mask/subpixel glyphs while color emoji glyphs keep their color.
func TestTextLinearGradientMetalPreservesColorEmoji(t *testing.T) {
	if _, err := metal.DefaultDevice(); err != nil {
		t.Skipf("no Metal device: %v", err)
	}
	bg := RGB(20, 20, 24)
	baseInk := RGB(120, 120, 126)
	hot := RGB(255, 255, 255)
	far := RGB(90, 90, 96)

	const (
		w     = 260
		h     = 48
		scale = 2
	)
	renderMetal := func(useGrad bool, opacity float32) *image.RGBA {
		tt := NewTester(func(c *Context) {
			Box(c).Size(w, h).Background(bg).Padding(12).AlignItems(Center).Children(func() {
				el := Text(c, "🐦 MMMMMMMM MMMMMMMM").FontSize(16).TextColor(baseInk).NoWrap()
				if useGrad {
					el.TextLinearGradient(LinearGradient{
						Angle: 90,
						Stops: []GradientStop{
							{Color: far, At: -0.2},
							{Color: hot, At: 0.25},
							{Color: hot, At: 0.4},
							{Color: far, At: 0.75},
							{Color: far, At: 1.2},
						},
					})
				}
				if opacity < 1 {
					el.Opacity(opacity)
				}
			})
		}, w, h)
		tt.SetScale(scale)
		tt.Frame()
		s := tt.h.last
		if s == nil {
			t.Fatal("missing rendered scene")
		}
		pix, err := metal.RenderOffscreen(s)
		if err != nil {
			t.Fatalf("metal.RenderOffscreen: %v", err)
		}
		return bgraToRGBA(pix, s.Width, s.Height)
	}

	plain := renderMetal(false, 1)
	grad := renderMetal(true, 1)
	dimmed := renderMetal(true, 0.5)

	emojiRect := image.Rect(12*scale, 8*scale, 36*scale, 40*scale)
	hotRect := image.Rect(70*scale, 8*scale, 108*scale, 40*scale)
	farRect := image.Rect(185*scale, 8*scale, 235*scale, 40*scale)

	plainChroma := maxChromaIn(plain, emojiRect)
	if plainChroma < 40 {
		t.Fatalf("metal baseline emoji chroma=%d, want >= 40", plainChroma)
	}
	gradChroma := maxChromaIn(grad, emojiRect)
	if gradChroma < plainChroma-5 {
		t.Fatalf("metal TextLinearGradient stripped emoji color: plain=%d grad=%d", plainChroma, gradChroma)
	}

	hotLuma := maxLumaIn(grad, hotRect)
	farLuma := maxLumaIn(grad, farRect)
	if hotLuma < 0.85 || farLuma > 0.50 || hotLuma-farLuma < 0.35 {
		t.Fatalf("metal TextLinearGradient did not modulate mask glyphs: hot=%.3f far=%.3f", hotLuma, farLuma)
	}

	dimHot := maxLumaIn(dimmed, hotRect)
	dimChroma := maxChromaIn(dimmed, emojiRect)
	if dimHot >= hotLuma-0.15 {
		t.Fatalf("metal Opacity(0.5) did not dim gradient text: full=%.3f dimmed=%.3f", hotLuma, dimHot)
	}
	if dimChroma >= gradChroma-10 || dimChroma < 15 {
		t.Fatalf("metal Opacity(0.5) did not dim color emoji proportionally: full=%d dimmed=%d", gradChroma, dimChroma)
	}
}
