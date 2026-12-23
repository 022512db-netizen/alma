package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/herdr"
)

// A mouse wheel's notch scrolls a herdr terminal three lines and sends a
// full-screen agent three wheel reports, on each system (Discord: INNOKSADK).
func TestHdtWheelDY(t *testing.T) {
	const lh = 20
	for _, c := range []struct {
		goos  string
		notch float32
	}{{"darwin", 40}, {"windows", 100}, {"linux", 53}} {
		view, app := hdtWheelDY(ui.InputEvent{DY: -c.notch}, lh, c.goos)
		if view != -3*lh {
			t.Errorf("%s: a notch up scrolls the view %v, want %v", c.goos, view, -3*lh)
		}
		if n := int(app / herdr.WheelNotchPx); n != -3 {
			t.Errorf("%s: a notch up makes %d wheel reports, want -3", c.goos, n)
		}
	}
	// A touchpad's deltas scroll the view as they come, and make a wheel
	// report for each line of them.
	if v, a := hdtWheelDY(ui.InputEvent{DY: 5 * lh, Precise: true}, lh, "darwin"); v != 5*lh || a != 5*herdr.WheelNotchPx {
		t.Errorf("precise: %v %v", v, a)
	}
	if v, a := hdtWheelDY(ui.InputEvent{Precise: true}, 0, "darwin"); v != 0 || a != 0 {
		t.Errorf("no movement: %v %v", v, a)
	}
}

// Scrolling up at the top of the screen reads the pane's history; what is
// scrolled until it comes is not lost: the view moves that far up into it,
// a page at most, and no snap back to the bottom follows (Discord:
// xiaoyumuxi).
func TestHdtScrollDuringHistoryRead(t *testing.T) {
	a := New()
	lines := 500
	pane := &hdtPane{ID: "p1", Agent: "claude", Scrollback: &lines}
	scroll := func(st *hdtScreenState, dy float32) {
		a.hdtScreenInput(st, pane, ui.InputEvent{Kind: ui.InputScroll, DY: dy, Precise: true})
	}
	fresh := func() *hdtScreenState {
		st := &hdtScreenState{paneID: "p1", loadingHistory: true, keepFromBottom: -1, pinned: true, contentH: 400, viewH: 400}
		st.metrics.lh = 20
		return st
	}
	st := fresh()
	scroll(st, -60)
	scroll(st, -60)
	scroll(st, 20) // back a little
	if st.scrollY != 0 {
		t.Fatalf("the view moved to %v while there was nothing above", st.scrollY)
	}
	st.historyRead("old\nscreen", true, false, 1000, 1)
	if got := st.keepFromBottom - st.contentH; got != 100 {
		t.Errorf("the view goes %v up into the history, want the 100 scrolled", got)
	}
	if st.pinned {
		t.Error("still pinned: the next frame goes back to the bottom")
	}
	if st.overTop != 0 {
		t.Errorf("overTop = %v left for the next read", st.overTop)
	}

	st = fresh()
	scroll(st, -5000)
	st.historyRead("old\nscreen", true, false, 1000, 1)
	if got := st.keepFromBottom - st.contentH; got != 320 {
		t.Errorf("a long flick goes %v up, want a page less a few lines (320)", got)
	}

	st = fresh()
	scroll(st, -60)
	st.historyRead("", false, false, 1000, 1)
	if st.history != nil || st.keepFromBottom >= 0 || st.overTop != 0 {
		t.Errorf("a failed read moved the view: %+v", st.keepFromBottom)
	}
}
