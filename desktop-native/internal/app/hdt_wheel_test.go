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
	// A touchpad's deltas pass as they come.
	if v, a := hdtWheelDY(ui.InputEvent{DY: 7, Precise: true}, lh, "darwin"); v != 7 || a != 7 {
		t.Errorf("precise: %v %v", v, a)
	}
}
