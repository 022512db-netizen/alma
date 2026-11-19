package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// TestSpinnerStillUnderReducedMotion: a loading spinner turns, and
// stands still, asking for no frames, when the system reduces motion
// (after T3Code #33795).
func TestSpinnerStillUnderReducedMotion(t *testing.T) {
	p := theme.Light()
	var deg float32
	view := func(c *ui.Context) {
		b := ui.Box(c).Size(20, 20)
		deg = spinDeg(b, "spin", time.Second)
		b.Children(func() { g5Spinner(c, 13, p.Foreground); pjSpinner(c, 11, p.Foreground) })
	}
	tt := ui.NewTester(view, 40, 40)
	tt.Frame()
	tt.Advance(250 * time.Millisecond)
	if deg < 45 {
		t.Fatalf("spinner at %v°, want it turning", deg)
	}
	// It goes on turning, on the frames it asks for (at the endless
	// animations' rate, ui's loopFPS).
	was := deg
	tt.Advance(100 * time.Millisecond)
	if deg == was {
		t.Fatalf("spinner stopped at %v°, want it turning", deg)
	}
	tt2 := ui.NewTester(view, 40, 40)
	tt2.SetPreferences(ui.Preferences{ReduceMotion: true, TextScale: 1})
	tt2.Frame()
	tt2.Advance(250 * time.Millisecond)
	if deg != 0 || tt2.FramePending() {
		t.Errorf("reduced motion: spinner at %v° (pending %v), want still", deg, tt2.FramePending())
	}
}
