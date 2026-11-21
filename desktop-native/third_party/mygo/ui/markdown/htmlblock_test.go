package markdown

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestParseHTMLBlock(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want []htmlSeg
	}{
		{"center div unwraps", `<div align="center"><b>Title</b></div>`,
			[]htmlSeg{{ui.Center, "<b>Title</b>"}}},
		{"p align right", `<p align=right>right side</p>`,
			[]htmlSeg{{ui.End, "right side"}}},
		{"img is an image", `<img src="logo.png" alt="Logo" width="80">`,
			[]htmlSeg{{ui.Start, "![Logo](<logo.png>)"}}},
		{"br breaks the line", "<p>one<br>two<br/>three</p>",
			[]htmlSeg{{ui.Start, "one\\\ntwo\\\nthree"}}},
		{"a href is a link", `<p>see <a href="https://x.y/a b">the docs</a></p>`,
			[]htmlSeg{{ui.Start, "see [the docs](<https://x.y/a b>)"}}},
		{"unknown tags keep their text", `<foo-bar x=1>kept <blink>text</blink></foo-bar>`,
			[]htmlSeg{{ui.Start, "kept text"}}},
		{"script drops with its content", "<div>a<script>alert(1)</script>b<style>p{}</style></div>",
			[]htmlSeg{{ui.Start, "ab"}}},
		{"headings and markdown escaped", "<h2>Use *stars* and #tags</h2>",
			[]htmlSeg{{ui.Start, "## Use \\*stars\\* and \\#tags"}}},
		{"list", "<ul><li>one</li><li>two</li></ul>",
			[]htmlSeg{{ui.Start, "- one\n\n- two"}}},
		{"summary bold", "<details><summary>More</summary>inside</details>",
			[]htmlSeg{{ui.Start, "<b>More</b>\n\ninside"}}},
		{"alignment changes split runs", `<h1 align="center">Name</h1><p>left</p>`,
			[]htmlSeg{{ui.Center, "# Name"}, {ui.Start, "left"}}},
		{"linked badges are images", `<p><a href="https://ci"><img src="b.svg" alt="CI"></a> <a href="x">text</a></p>`,
			[]htmlSeg{{ui.Start, "![CI](<b.svg>) [text](<x>)"}}},
		{"comments drop", "<!-- hidden --><p>shown</p>", []htmlSeg{{ui.Start, "shown"}}},
		{"tags alone show nothing", "</div>", nil},
	}
	for _, tc := range cases {
		hb := parseHTMLBlock(tc.src, nil)
		if len(hb.segs) != len(tc.want) {
			t.Errorf("%s: segs %q, want %q", tc.name, hb.segs, tc.want)
			continue
		}
		for k := range tc.want {
			if hb.segs[k] != tc.want[k] {
				t.Errorf("%s: seg %d %+v, want %+v", tc.name, k, hb.segs[k], tc.want[k])
			}
		}
	}
	if w := parseHTMLBlock(`<img src="a.png" width="120px">`, nil).widths["a.png"]; w != 120 {
		t.Errorf("img width %v, want 120", w)
	}
}

// A README's <div align="center"> closes blocks later: the blocks
// between take its alignment, and its tags alone show nothing.
func TestParseHTMLBlockAlignAcrossBlocks(t *testing.T) {
	open := parseHTMLBlock(`<div align="center">`, nil)
	if len(open.segs) != 0 || len(open.after) != 1 || open.after[0] != ui.Center {
		t.Fatalf("open: %+v", open)
	}
	closed := parseHTMLBlock(`</div>`, open.after)
	if len(closed.segs) != 0 || len(closed.after) != 0 {
		t.Fatalf("close: %+v", closed)
	}
	mid := parseHTMLBlock(`<p>inside</p>`, open.after)
	if len(mid.segs) != 1 || mid.segs[0].align != ui.Center {
		t.Fatalf("inside: %+v", mid)
	}
}

func testPNG(t *testing.T, w, h int, col color.RGBA) ui.ImageSource {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, col)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	src, err := ui.DecodeBitmap(buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	return src
}

// ink returns the horizontal extent of the pixels in r that differ from
// its first one, the background.
func ink(img *image.RGBA, r ui.Rect) (lo, hi int) {
	lo, hi = -1, -1
	y0, y1 := int(r.Y), int(r.Y+r.H)
	x0, x1 := int(r.X), int(r.X+r.W)
	bg := img.RGBAAt(x0, y0)
	for x := x0; x < x1; x++ {
		for y := y0; y < y1; y++ {
			if c := img.RGBAAt(x, y); c != bg {
				if lo < 0 {
					lo = x
				}
				hi = x
				break
			}
		}
	}
	return lo, hi
}

// redBox is the extent of the pure red pixels of img.
func redBox(img *image.RGBA) (x0, x1, y0, y1 int) {
	x0, y0, x1, y1 = -1, -1, -1, -1
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			c := img.RGBAAt(x, y)
			if c.R > 240 && c.G < 20 && c.B < 20 {
				if x0 < 0 || x < x0 {
					x0 = x
				}
				if x > x1 {
					x1 = x
				}
				if y0 < 0 {
					y0 = y
				}
				y1 = y
			}
		}
	}
	return
}

// A README's HTML header shows as content, as the Electron app's
// Streamdown (rehype-raw) does: no tags as code, the image at its width
// and centered, the centered text centered, unknown tags' text kept.
func TestHTMLBlockShowsAsContent(t *testing.T) {
	const w = 600
	red := testPNG(t, 200, 100, color.RGBA{255, 0, 0, 255})
	src := "<div align=\"center\">\n" +
		"<img src=\"logo.png\" width=\"80\" alt=\"logo\">\n" +
		"<h1>Project Title</h1>\n" +
		"<p align=\"center\">A <b>bold</b> tagline<br>second line <a href=\"https://x.y\">docs</a></p>\n" +
		"</div>\n\n" +
		"<div align=\"center\">\n\nSummary\n\n</div>\n\n" +
		"<custom-thing>kept words</custom-thing>\n\n" +
		"Left paragraph that is long enough to tell where it starts\n"
	o := &Options{LoadImage: func(url string) (ui.ImageSource, error) {
		if url == "logo.png" {
			return red, nil
		}
		return nil, nil
	}}
	view := func(c *ui.Context) {
		ui.Column(c).Width(w).Background(ui.RGB(255, 255, 255)).Children(func() { View(c, src, o) })
	}
	tt := ui.NewTester(view, w, 600)
	for range 5 {
		tt.Frame()
	}
	for _, s := range tt.Texts() {
		if strings.Contains(s, "<div") || strings.Contains(s, "<img") || strings.Contains(s, "</") || strings.Contains(s, "<custom") {
			t.Errorf("HTML shows as text: %q", s)
		}
	}
	for _, s := range []string{"Project Title", "tagline", "second line", "docs", "Summary", "kept words"} {
		if !tt.HasText(s) {
			t.Errorf("%q not shown; texts %q", s, tt.Texts())
		}
	}
	img := tt.Image()
	x0, x1, _, _ := redBox(img)
	if x0 < 0 {
		t.Fatal("image not drawn")
	}
	if iw := x1 - x0 + 1; iw < 78 || iw > 82 {
		t.Errorf("image %dpx wide, want its width attribute's 80", iw)
	}
	if mid := (x0 + x1) / 2; mid < w/2-6 || mid > w/2+6 {
		t.Errorf("image centered at %d, want %d", mid, w/2)
	}
	for _, s := range []string{"Project Title", "Summary"} {
		r, ok := tt.Find(s)
		if !ok {
			continue
		}
		lo, hi := ink(img, r)
		if mid := (lo + hi) / 2; lo < 0 || mid < w/2-12 || mid > w/2+12 {
			t.Errorf("%q ink %d..%d, want centered on %d", s, lo, hi, w/2)
		}
	}
	if r, ok := tt.Find("Left paragraph"); ok {
		if lo, _ := ink(img, r); lo > 20 {
			t.Errorf("paragraph after the divs starts at %d, want the left", lo)
		}
	}
}
