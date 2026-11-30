package app

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

// TestFa3RenderSVGShadowsSpans checks that ui.RenderSVG keeps what it
// used to leave out: box shadows (blurred SVG shapes), the color and
// weight of each rich text span and its underline, and an effect (a
// backdrop blur) as the frame's pixels.
func TestFa3RenderSVGShadowsSpans(t *testing.T) {
	// A light palette built by an earlier test leaves shadows off.
	defer func(v bool) { ui.FlatShadows = v }(ui.FlatShadows)
	ui.FlatShadows = false
	red, blue := ui.RGB(220, 20, 30), ui.RGB(10, 40, 200)
	svg := string(ui.RenderSVG(func(c *ui.Context) {
		ui.Column(c).Fill().Background(ui.RGB(255, 255, 255)).Padding(24).Children(func() {
			ui.Box(c).Width(120).Height(60).Radius(12).Background(ui.RGB(250, 250, 250)).Shadow(0, 4, 16, 0, ui.RGBA(0, 0, 0, 0.3))
			ui.RichText(c,
				ui.Span{Text: "plain "},
				ui.Span{Text: "red", Color: red, Underline: true},
				ui.Span{Text: " bold", Color: blue, Weight: 700},
			).FontSize(16)
			ui.Box(c).Width(80).Height(40).BackdropBlur(8).Background(ui.RGBA(255, 255, 255, 0.4))
		})
	}, 320, 240, 2))
	if !strings.Contains(svg, "<feGaussianBlur") {
		t.Fatalf("no shadow blur in %s", svg)
	}
	if !strings.Contains(svg, `fill="rgb(220,20,30)"`) || !strings.Contains(svg, `fill="rgb(10,40,200)"`) {
		t.Fatalf("span colors missing: %s", svg)
	}
	if !strings.Contains(svg, `font-weight="700"`) {
		t.Fatalf("span weight missing: %s", svg)
	}
	if !strings.Contains(svg, ">red</text>") || !strings.Contains(svg, "> bold</text>") {
		t.Fatalf("span runs missing: %s", svg)
	}
	// The underline: a fill of the red span's color other than its text.
	if strings.Count(svg, `fill="rgb(220,20,30)"`) < 2 {
		t.Fatalf("underline missing: %s", svg)
	}
	if !strings.Contains(svg, "data:image/png") {
		t.Fatalf("backdrop blur not embedded: %s", svg)
	}
}
