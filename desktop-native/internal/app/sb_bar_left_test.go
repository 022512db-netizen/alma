package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// TestSbBarAtLeft: with ScrollbarStart the sidebar list's scroll bar runs
// down its left edge (Discord: Been): the × at a row's very end is pressed
// where the bar used to be, and a click on the left track scrolls there.
func TestSbBarAtLeft(t *testing.T) {
	var sc ui.ScrollState
	clicked := -1
	view := func(c *ui.Context) {
		ui.Scroll(c.Key("sb-left")).TrackScroll(&sc).ScrollbarStart().Width(300).Height(300).Background(ui.RGB(255, 255, 255)).Children(func() {
			for i := 0; i < 30; i++ {
				ui.Row(c.Key(i)).Height(40).Children(func() {
					ui.Box(c).Grow(1)
					if ui.Box(c.Key("x")).Width(10).Height(40).Clicked() {
						clicked = i
					}
				})
			}
		})
	}
	tt := ui.NewTester(view, 300, 300)
	tt.Frame()
	tt.Move(296, 250) // the bars show while the pointer is over the scroller
	tt.Frame()
	tt.Frame()
	tt.ClickAt(296, 250)
	tt.Frame()
	if sc.Y != 0 || clicked != 6 {
		t.Fatalf("a press at the row's end: offset %v, × of row %d; want row 6's × and no scroll", sc.Y, clicked)
	}
	clicked = -1
	tt.Move(4, 250)
	tt.Frame()
	tt.ClickAt(4, 250)
	tt.Frame()
	if sc.Y < 600 || clicked != -1 {
		t.Fatalf("a click on the left track: offset %v, row %d pressed; want the thumb there", sc.Y, clicked)
	}
}
