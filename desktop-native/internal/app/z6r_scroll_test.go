package app

import (
	"fmt"
	"image"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// z6rScrollView is a retro-themed 200×200 Scroll of 40 rows 20 tall.
func z6rScrollView(theme string) (func(c *ui.Context), *float32) {
	rowW := new(float32)
	return func(c *ui.Context) {
		t := &ui.Theme{Background: ui.Hex("#ffffff"), Text: ui.Hex("#000000")}
		z6rScrollUI(theme, t)
		c.SetTheme(t)
		ui.Scroll(c).Width(200).Height(200).Background(ui.Hex("#ffffff")).Children(func() {
			for i := range 40 {
				r := ui.Text(c, fmt.Sprintf("row %02d", i)).Height(20).FillWidth()
				if i == 0 {
					*rowW = r.LayoutBounds().W
				}
			}
		})
	}, rowW
}

func z6rPx(img *image.RGBA, x, y int) string {
	c := img.RGBAAt(x, y)
	return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B)
}

// The classic retro bar (Windows, Linux) takes a 10px gutter from the
// content, fills it with the theme's track, and its arrows scroll 40px,
// again every 50ms after 250ms held; the track pages by the view less 40.
func TestZ6RClassicScrollbar(t *testing.T) {
	old := ui.ScrollbarsOnScroll
	ui.ScrollbarsOnScroll = false
	defer func() { ui.ScrollbarsOnScroll = old }()
	view, rowW := z6rScrollView("winxp")
	tt := ui.NewTester(view, 200, 200)
	tt.Frame()
	tt.Frame()
	if *rowW != 190 {
		t.Fatalf("rows %v wide, want 190 beside the gutter", *rowW)
	}
	img := tt.Image()
	if got := z6rPx(img, 195, 100); got != "#f2f4f8" {
		t.Fatalf("track %s, want #f2f4f8", got)
	}
	// The thumb: 176·200/800 = 44 long from 12, 6 wide 2 in.
	if got := z6rPx(img, 195, 30); got != "#c7d8f6" {
		t.Fatalf("thumb %s, want #c7d8f6", got)
	}
	// top is the row offset scrolled away: from the first row shown whole
	// (Find gives what shows).
	top := func() float32 {
		for i := range 40 {
			if r, ok := tt.Find(fmt.Sprintf("row %02d", i)); ok && r.H == 20 {
				return r.Y - float32(i*20)
			}
		}
		return 1e9
	}
	y0 := top()
	tt.Press(195, 195) // the down arrow
	tt.Frame()
	if d := y0 - top(); d != 40 {
		t.Fatalf("arrow scrolled %v, want 40", d)
	}
	tt.Advance(260 * time.Millisecond)
	tt.Frame()
	if d := y0 - top(); d != 80 {
		t.Fatalf("held arrow scrolled %v after 250ms, want 80", d)
	}
	tt.Advance(50 * time.Millisecond)
	tt.Frame()
	if d := y0 - top(); d != 120 {
		t.Fatalf("held arrow scrolled %v after 300ms, want 120", d)
	}
	if got := z6rPx(tt.Image(), 195, 194); got != "#838da1" {
		t.Fatalf("held arrow %s, want the hot #838da1", got)
	}
	tt.Release(195, 195)
	tt.Advance(200 * time.Millisecond)
	tt.Frame()
	if d := y0 - top(); d != 120 {
		t.Fatalf("let go, still scrolling: %v", d)
	}
	// A press on the track below the thumb pages max(175, 160) = 175.
	tt.Press(195, 180)
	tt.Release(195, 180)
	tt.Frame()
	if d := y0 - top(); d != 295 {
		t.Fatalf("track page scrolled to %v, want 295", d)
	}
}

// Without the hook nothing changes: no gutter.
func TestZ6RScrollbarDefault(t *testing.T) {
	old := ui.ScrollbarsOnScroll
	ui.ScrollbarsOnScroll = false
	defer func() { ui.ScrollbarsOnScroll = old }()
	view, rowW := z6rScrollView("not-retro")
	tt := ui.NewTester(view, 200, 200)
	tt.Frame()
	tt.Frame()
	if *rowW != 200 {
		t.Fatalf("rows %v wide, want 200", *rowW)
	}
}

// On macOS the retro bar is an overlay: no gutter.
func TestZ6ROverlayScrollbar(t *testing.T) {
	old := ui.ScrollbarsOnScroll
	ui.ScrollbarsOnScroll = true
	defer func() { ui.ScrollbarsOnScroll = old }()
	view, rowW := z6rScrollView("win98")
	tt := ui.NewTester(view, 200, 200)
	tt.Frame()
	tt.Frame()
	if *rowW != 200 {
		t.Fatalf("rows %v wide, want 200", *rowW)
	}
}
