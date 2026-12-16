package ui_test

import (
	"image"
	"testing"

	"github.com/egoist/mygo/ui"
)

func maxPixelChroma(img *image.RGBA, r image.Rectangle) int {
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

func maxPixelLuma(img *image.RGBA, r image.Rectangle) float64 {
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

// TestTextLinearGradientPreservesColorEmoji verifies that TextLinearGradient
// paints monochrome mask glyphs with the gradient stops (including stop
// positions outside [0, 1]) while leaving color emoji glyphs in their own
// colors, respects Opacity, and is cleared by a subsequent TextColor call.
func TestTextLinearGradientPreservesColorEmoji(t *testing.T) {
	bg := ui.RGB(20, 20, 24)
	baseInk := ui.RGB(120, 120, 126)
	hot := ui.RGB(255, 255, 255)
	far := ui.RGB(90, 90, 96)

	const (
		w     = 260
		h     = 48
		scale = 2
	)
	render := func(useGrad, clearWithColor bool, opacity float32) *image.RGBA {
		tt := ui.NewTester(func(c *ui.Context) {
			ui.Box(c).Size(w, h).Background(bg).Padding(12).AlignItems(ui.Center).Children(func() {
				el := ui.Text(c, "🐦 MMMMMMMM MMMMMMMM").FontSize(16).TextColor(baseInk).NoWrap()
				if useGrad {
					el.TextLinearGradient(ui.LinearGradient{
						Angle: 90,
						Stops: []ui.GradientStop{
							{Color: far, At: -0.2},
							{Color: hot, At: 0.25},
							{Color: hot, At: 0.4},
							{Color: far, At: 0.75},
							{Color: far, At: 1.2},
						},
					})
				}
				if clearWithColor {
					el.TextColor(baseInk)
				}
				if opacity < 1 {
					el.Opacity(opacity)
				}
			})
		}, w, h)
		tt.SetScale(scale)
		tt.Frame()
		return tt.Image()
	}

	plain := render(false, false, 1)
	grad := render(true, false, 1)
	cleared := render(true, true, 1)
	dimmed := render(true, false, 0.5)

	// Left region covers the leading bird emoji; middle region sits inside
	// the hot stop (25%..40%); right region sits past the far stop (>75%).
	emojiRect := image.Rect(12*scale, 8*scale, 36*scale, 40*scale)
	hotRect := image.Rect(70*scale, 8*scale, 108*scale, 40*scale)
	farRect := image.Rect(185*scale, 8*scale, 235*scale, 40*scale)

	plainChroma := maxPixelChroma(plain, emojiRect)
	if plainChroma < 40 {
		t.Fatalf("expected baseline emoji to render with color chroma >= 40, got %d", plainChroma)
	}
	gradChroma := maxPixelChroma(grad, emojiRect)
	if gradChroma < plainChroma-5 {
		t.Fatalf("TextLinearGradient stripped emoji color: plain chroma=%d, gradient chroma=%d", plainChroma, gradChroma)
	}

	hotLuma := maxPixelLuma(grad, hotRect)
	farLuma := maxPixelLuma(grad, farRect)
	if hotLuma < 0.85 || farLuma > 0.50 || hotLuma-farLuma < 0.35 {
		t.Fatalf("TextLinearGradient did not modulate mask glyphs: hotLuma=%.3f farLuma=%.3f", hotLuma, farLuma)
	}

	// TextColor after TextLinearGradient restores uniform solid ink.
	clearedHot := maxPixelLuma(cleared, hotRect)
	clearedFar := maxPixelLuma(cleared, farRect)
	if clearedHot-clearedFar > 0.05 {
		t.Fatalf("TextColor did not clear TextLinearGradient: hot=%.3f far=%.3f", clearedHot, clearedFar)
	}

	// Opacity applies cleanly to both gradient text and color emoji.
	dimHot := maxPixelLuma(dimmed, hotRect)
	dimChroma := maxPixelChroma(dimmed, emojiRect)
	if dimHot >= hotLuma-0.15 {
		t.Fatalf("Opacity(0.5) did not dim gradient text: full=%.3f dimmed=%.3f", hotLuma, dimHot)
	}
	if dimChroma >= gradChroma-10 || dimChroma < 15 {
		t.Fatalf("Opacity(0.5) did not dim color emoji proportionally: full=%d dimmed=%d", gradChroma, dimChroma)
	}
}
