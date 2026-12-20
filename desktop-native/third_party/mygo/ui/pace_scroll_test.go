package ui

import (
	"testing"
	"time"
)

// alma patch: a scroll goes at the display's rate while a view asks for a
// slower pace (a 25 fps thinking orb), and the pace comes back once the
// scroll stops.
func TestScrollUnpinsAnimationFrameRate(t *testing.T) {
	var ls ListState
	tt := NewTester(func(c *Context) {
		c.AnimationFrameRate(30)
		List(c.Key("l"), &ls, 200, func(i int) {
			Box(c.Key(i)).Height(40).FillWidth()
		}).Width(200).Height(100)
	}, 200, 100)
	tt.SetRefreshRate(120)
	tt.Frame()
	tt.Advance(100 * time.Millisecond)
	if tt.h.frameRate != 30 {
		t.Fatalf("before the scroll the display link asked for %v fps, want 30", tt.h.frameRate)
	}
	for range 20 {
		tt.Scroll(50, 50, 0, -10)
		tt.Advance(8 * time.Millisecond)
		if tt.h.frameRate != 0 {
			t.Fatalf("while scrolling the display link asked for %v fps, want the display's rate (0)", tt.h.frameRate)
		}
	}
	tt.Advance(500 * time.Millisecond)
	if tt.h.frameRate != 30 {
		t.Errorf("after the scroll the display link asked for %v fps, want 30 again", tt.h.frameRate)
	}
}
