package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// TestSbTrackPressReachesTheRow: an overlay scroll bar's track, off its
// thumb, takes no press: a row's trailing button half under it (the
// sidebar's ×) is pressed, and the list stays put instead of paging away
// (Discord: Been). The thumb still drags.
func TestSbTrackPressReachesTheRow(t *testing.T) {
	var sc ui.ScrollState
	clicked := -1
	view := func(c *ui.Context) {
		ui.Scroll(c.Key("sb-track")).TrackScroll(&sc).Width(300).Height(300).Background(ui.RGB(255, 255, 255)).Children(func() {
			for i := 0; i < 30; i++ {
				ui.Row(c.Key(i)).Height(40).Children(func() {
					ui.Box(c).Grow(1)
					// The × a row shows at its end, under the bar's track.
					if ui.Box(c.Key("x")).Width(20).Height(40).Clicked() {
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
	// The track below the thumb (30 rows over 300: the thumb is the top tenth).
	tt.ClickAt(296, 250)
	tt.Frame()
	if sc.Y != 0 {
		t.Fatalf("a press on the track scrolled the list to %v", sc.Y)
	}
	if clicked != 6 {
		t.Fatalf("the press reached row %d's ×, want row 6's", clicked)
	}
	// The thumb, at the top, still drags.
	clicked = -1
	tt.Move(296, 10)
	tt.Frame()
	tt.Press(296, 10)
	tt.Move(296, 110)
	tt.Frame()
	tt.Release(296, 110)
	tt.Frame()
	if sc.Y <= 0 {
		t.Fatalf("dragging the thumb did not scroll (%v)", sc.Y)
	}
	if clicked != -1 {
		t.Fatalf("a thumb drag pressed row %d's ×", clicked)
	}
}
