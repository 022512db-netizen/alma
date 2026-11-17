package svg

import (
	"image"
	"image/color"
	"testing"
)

func render(t *testing.T, src string, w, h int) *image.RGBA {
	t.Helper()
	d, err := Parse([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	d.Draw(dst, color.NRGBA{A: 255}, true)
	return dst
}

// ink returns the box of the pixels in r that is wants, and how many.
func ink(img *image.RGBA, r image.Rectangle, is func(c color.RGBA) bool) (image.Rectangle, int) {
	var b image.Rectangle
	n := 0
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			if !is(img.RGBAAt(x, y)) {
				continue
			}
			p := image.Rect(x, y, x+1, y+1)
			if n == 0 {
				b = p
			} else {
				b = b.Union(p)
			}
			n++
		}
	}
	return b, n
}

func red(c color.RGBA) bool   { return c.A > 200 && c.R > 200 && c.G < 60 && c.B < 60 }
func green(c color.RGBA) bool { return c.A > 128 && c.G > 120 && c.R < 80 && c.B < 80 }
func dark(c color.RGBA) bool  { return c.A > 128 && c.R < 80 && c.G < 80 && c.B < 80 }

// A diagram as models draw them: a label, and an arrow whose head is a
// marker.
const diagram = `<svg xmlns="http://www.w3.org/2000/svg" width="200" height="140" viewBox="0 0 200 140">
  <defs>
    <marker id="arrow" markerWidth="10" markerHeight="7" refX="10" refY="3.5" orient="auto">
      <polygon points="0 0, 10 3.5, 0 7" fill="red"/>
    </marker>
    <marker id="ctx" markerWidth="6" markerHeight="6" refX="6" refY="3" orient="auto-start-reverse" viewBox="0 0 6 6">
      <path d="M0,0 L6,3 L0,6 z" fill="context-stroke"/>
    </marker>
    <style>.box text { fill: #00c000; font-family: Helvetica, Arial, sans-serif; }</style>
  </defs>
  <text x="10" y="40" font-size="24" font-family="Arial, sans-serif">Hello &amp; SVG</text>
  <g class="box"><text x="100" y="125" font-size="16" text-anchor="middle">centered</text></g>
  <line x1="10" y1="80" x2="180" y2="80" stroke="blue" stroke-width="2" marker-end="url(#arrow)"/>
  <path d="M190,10 L190,100" stroke="red" stroke-width="2" fill="none" marker-start="url(#ctx)"/>
</svg>`

func TestMarkers(t *testing.T) {
	img := render(t, diagram, 200, 140)
	// The head points right, with its tip at the end of the line: 20×14
	// at a stroke 2 wide.
	b, n := ink(img, image.Rect(150, 65, 185, 95), red)
	if n < 60 {
		t.Fatalf("arrowhead: %d red pixels near the end of the line", n)
	}
	if b.Min.X < 158 || b.Max.X > 182 || b.Min.Y < 71 || b.Max.Y > 89 {
		t.Errorf("arrowhead at %v, want within (158,71)-(182,89)", b)
	}
	// The head is widest at its back.
	if !red(img.RGBAAt(162, 75)) || red(img.RGBAAt(178, 75)) {
		t.Errorf("arrowhead points the wrong way")
	}
	// auto-start-reverse turns the start marker back up the path, painted
	// in the path's stroke: it is wider than the stroke at the top.
	if _, n := ink(img, image.Rect(183, 8, 189, 20), red); n == 0 {
		t.Errorf("start marker in context-stroke missing")
	}
}

func TestText(t *testing.T) {
	if !PrepareFonts() {
		t.Skip("no system fonts")
	}
	img := render(t, diagram, 200, 140)
	b, n := ink(img, image.Rect(0, 0, 200, 60), dark)
	if n < 150 {
		t.Fatalf("text: %d dark pixels", n)
	}
	// "Hello & SVG" at 24px sits on y=40 and starts at x=10.
	if b.Min.X < 9 || b.Min.X > 16 || b.Max.Y > 47 || b.Max.Y < 38 || b.Min.Y > 26 || b.Dx() < 90 {
		t.Errorf("text ink at %v", b)
	}
	// The style sheet's descendant rule colours the label green, and
	// text-anchor centres it on x=100.
	g, n := ink(img, image.Rect(0, 100, 200, 140), green)
	if n < 50 {
		t.Fatalf("centered label: %d green pixels", n)
	}
	if mid := (g.Min.X + g.Max.X) / 2; mid < 96 || mid > 104 {
		t.Errorf("centered label spans %v, centre %d", g, mid)
	}
}

func TestTextSpaces(t *testing.T) {
	items := []textItem{{}, {run: true, text: "\n   a  "}, {}, {run: true, text: "  b\n"}, {run: true, text: "  "}}
	collapseSpaces(items)
	if items[1].text != "a " || items[3].text != "b" || items[4].text != "" {
		t.Errorf("got %q %q %q", items[1].text, items[3].text, items[4].text)
	}
}
