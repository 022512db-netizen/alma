package app

import (
	"image"
	"math"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// m2BarInk counts the pixels of the right 12 DIPs of img that are not the
// background: the overlay scroll bar, when it shows.
func m2BarInk(img *image.RGBA, scale int) int {
	b := img.Bounds()
	n := 0
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Max.X - 12*scale; x < b.Max.X; x++ {
			c := img.RGBAAt(x, y)
			if c.R < 250 || c.G < 250 || c.B < 250 {
				n++
			}
		}
	}
	return n
}

// TestM2ProgrammaticScrollHidesBar: a scroll the app makes (a chat pinned
// to its end as it grows, herdr's) does not show the overlay bar, as
// Chromium's; one the user makes does.
func TestM2ProgrammaticScrollHidesBar(t *testing.T) {
	old := ui.ScrollbarsOnScroll
	ui.ScrollbarsOnScroll = true
	defer func() { ui.ScrollbarsOnScroll = old }()
	var sc ui.ScrollState
	rows := 10
	view := func(c *ui.Context) {
		ui.Scroll(c.Key("m2-sc")).TrackScroll(&sc).Width(400).Height(300).Background(ui.RGB(255, 255, 255)).Children(func() {
			for i := 0; i < rows; i++ {
				ui.Box(c.Key(i)).Height(40).Background(ui.RGB(255, 255, 255))
			}
		})
	}
	tt := ui.NewTester(view, 400, 300)
	tt.Frame()
	tt.Move(200, 150)
	for i := 0; i < 5; i++ {
		rows += 10
		sc.Y = math.MaxFloat32 // pinned to the end, as hdc_chatview's follow
		tt.Frame()
		tt.Advance(16 * time.Millisecond)
		if n := m2BarInk(tt.Image(), 1); n != 0 {
			t.Fatalf("growth %d: the bar shows after a programmatic scroll (%d px)", i, n)
		}
	}
	tt.Wheel(200, 150, 0, -120)
	tt.Advance(100 * time.Millisecond)
	tt.Frame()
	if m2BarInk(tt.Image(), 1) == 0 {
		t.Fatal("the bar does not show after a wheel scroll")
	}
}

// TestM2PaFormatInputsOrder: history lists the values in the placeholders'
// order (the runner's), the rest sorted after them.
func TestM2PaFormatInputsOrder(t *testing.T) {
	v := map[string]any{"lang": "Japanese", "text": "Hello world", "extra": "x"}
	if got := qwPaFormatInputs(v, "text", "lang"); got != "text: Hello world, lang: Japanese, extra: x" {
		t.Fatalf("got %q", got)
	}
	if got := qwPaFormatInputs(v); got != "extra: x, lang: Japanese, text: Hello world" {
		t.Fatalf("unordered %q", got)
	}
}
