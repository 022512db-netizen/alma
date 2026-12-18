package ui

import (
	"testing"
	"time"
)

// A view asking for AnimationFrameRate(60) is built 60 times a second on a
// 120 Hz display, not at each refresh, and at each refresh of a 60 Hz one;
// while something else asks for AnimationFrame the window draws at the
// display's rate all the same.
func TestAnimationFrameRate(t *testing.T) {
	count := func(t *testing.T, hz float32, view func(c *Context)) int {
		t.Helper()
		frames := 0
		tt := NewTester(func(c *Context) {
			frames++
			view(c)
		}, 200, 100)
		tt.SetRefreshRate(hz)
		tt.Frame()
		frames = 0
		tt.Advance(time.Second)
		return frames
	}
	paced := func(c *Context) { c.AnimationFrameRate(60) }
	if n := count(t, 120, paced); n < 58 || n > 62 {
		t.Errorf("AnimationFrameRate(60) built %d frames in a second at 120 Hz, want about 60", n)
	}
	if n := count(t, 60, paced); n < 58 || n > 62 {
		t.Errorf("AnimationFrameRate(60) built %d frames in a second at 60 Hz, want about 60", n)
	}
	both := func(c *Context) {
		c.AnimationFrameRate(60)
		c.AnimationFrame()
	}
	if n := count(t, 120, both); n < 110 {
		t.Errorf("AnimationFrameRate(60) with AnimationFrame built %d frames in a second at 120 Hz, want one a refresh", n)
	}
	if n := count(t, 120, func(c *Context) { c.AnimationFrameRate(0) }); n < 110 {
		t.Errorf("AnimationFrameRate(0) built %d frames in a second at 120 Hz, want one a refresh", n)
	}
}

// A change from outside the view (Context.Invalidate) between paced frames draws
// at once rather than waiting for the pace.
func TestAnimationFrameRateChangeDrawsAtOnce(t *testing.T) {
	frames := 0
	tt := NewTester(func(c *Context) {
		frames++
		c.AnimationFrameRate(30)
	}, 200, 100)
	tt.SetRefreshRate(120)
	tt.Frame()
	tt.Advance(10 * time.Millisecond) // a refresh after the frame: not due
	before := frames
	tt.h.invalidate() // as Context.Invalidate does
	tt.Advance(9 * time.Millisecond)
	if frames == before {
		t.Errorf("an Invalidate between paced frames drew nothing within a refresh")
	}
}
