package app

// An <svg> a model writes into its reply shows as the picture, as
// Electron's rehype-raw showed it, with its text and arrowheads: not as
// the muted source of an HTML block (Discord, 2026-11-16).

import (
	"image"
	"image/png"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

const svgInlineReply = `Here is the flow:

<svg xmlns="http://www.w3.org/2000/svg" width="320" height="120" viewBox="0 0 320 120">
  <defs>
    <marker id="a" markerWidth="10" markerHeight="7" refX="10" refY="3.5" orient="auto">
      <polygon points="0 0, 10 3.5, 0 7" fill="#e00000"/>
    </marker>
    <linearGradient id="g" x1="0" x2="1"><stop offset="0" stop-color="#2060ff"/><stop offset="1" stop-color="#20c0ff"/></linearGradient>
    <style>.lbl { font: bold 16px sans-serif; fill: #ffffff; }</style>
  </defs>
  <rect x="10" y="30" width="110" height="50" rx="8" fill="url(#g)"/>
  <text class="lbl" x="65" y="55" text-anchor="middle" dominant-baseline="middle">Client</text>
  <line x1="120" y1="55" x2="200" y2="55" stroke="#e00000" stroke-width="2" marker-end="url(#a)"/>
  <rect x="200" y="30" width="110" height="50" rx="8" fill="url(#g)"/>
  <text class="lbl" x="255" y="55" text-anchor="middle" dominant-baseline="middle">Server</text>
</svg>

Done.
`

func TestSVGInlineInReply(t *testing.T) {
	a := New()
	t.Cleanup(a.Close)
	view := func(c *ui.Context) {
		md := a.hdcMarkdown(a.palette(c))
		ui.Column(c).Fill().Padding(20).Children(func() { markdown.View(c, svgInlineReply, &md.reply) })
	}
	tt := ui.NewTester(view, 600, 400)
	reddish := func(img *image.RGBA) int {
		n := 0
		for y := 0; y < img.Bounds().Dy(); y++ {
			for x := 0; x < img.Bounds().Dx(); x++ {
				c := img.RGBAAt(x, y)
				if c.R > 200 && c.G < 60 && c.B < 60 {
					n++
				}
			}
		}
		return n
	}
	var img *image.RGBA
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); {
		tt.Frame()
		if img = tt.Image(); reddish(img) > 50 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if p := os.Getenv("ALMA_SVG_SHOT"); p != "" {
		if f, err := os.Create(p); err == nil {
			png.Encode(f, img)
			f.Close()
		}
	}
	for _, s := range tt.Texts() {
		if strings.Contains(s, "<svg") || strings.Contains(s, "marker") {
			t.Fatalf("the svg shows as its source: %q", s)
		}
	}
	if !tt.HasText("Done.") {
		t.Fatalf("text after the svg missing: %v", tt.Texts())
	}
	if n := reddish(img); n < 50 {
		t.Fatalf("the svg's arrow is not drawn: %d red pixels", n)
	}
}
