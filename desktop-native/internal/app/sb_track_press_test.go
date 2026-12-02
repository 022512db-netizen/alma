package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// TestSbTrackPressReachesTheRow: a row's trailing button half under an
// overlay scroll bar (the sidebar's ×, 4.875 from the row's end) is pressed
// off the bar, and the list stays put (Discord: Been); a click on the bar's
// track over it scrolls the list there instead of pressing it; the thumb
// still drags.
func TestSbTrackPressReachesTheRow(t *testing.T) {
	var sc ui.ScrollState
	clicked := -1
	view := func(c *ui.Context) {
		ui.Scroll(c.Key("sb-track")).TrackScroll(&sc).Width(300).Height(300).Background(ui.RGB(255, 255, 255)).Children(func() {
			for i := 0; i < 30; i++ {
				ui.Row(c.Key(i)).Height(40).Children(func() {
					ui.Box(c).Grow(1)
					// The × a row shows at its end, half under the bar's track.
					if ui.Box(c.Key("x")).Width(20).Height(40).Clicked() {
						clicked = i
					}
					ui.Box(c).Width(4.875).Height(40)
				})
			}
		})
	}
	tt := ui.NewTester(view, 300, 300)
	tt.Frame()
	tt.Move(285, 250) // the bars show while the pointer is over the scroller
	tt.Frame()
	tt.Frame()
	// The ×'s middle, off the bar.
	tt.ClickAt(285, 250)
	tt.Frame()
	if sc.Y != 0 {
		t.Fatalf("a press on the × scrolled the list to %v", sc.Y)
	}
	if clicked != 6 {
		t.Fatalf("the press reached row %d's ×, want row 6's", clicked)
	}
	// The track below the thumb (30 rows over 300: the thumb is the top
	// tenth), over the ×'s end: the thumb comes there, its middle under the
	// pointer.
	clicked = -1
	tt.Move(296, 250)
	tt.Frame()
	tt.ClickAt(296, 250)
	tt.Frame()
	if sc.Y < 600 || clicked != -1 {
		t.Fatalf("a click on the track: offset %v, × of row %d pressed; want the thumb there and no ×", sc.Y, clicked)
	}
	// The thumb, now there, still drags.
	from := sc.Y
	tt.Press(296, 250)
	tt.Move(296, 150)
	tt.Frame()
	tt.Release(296, 150)
	tt.Frame()
	if sc.Y >= from {
		t.Fatalf("dragging the thumb up did not scroll (%v → %v)", from, sc.Y)
	}
	if clicked != -1 {
		t.Fatalf("a thumb drag pressed row %d's ×", clicked)
	}
}
