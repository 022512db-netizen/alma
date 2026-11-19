package ui

import (
	"testing"
	"time"
)

// An endless animation (a spinner, a pulse, keyframes repeating for ever)
// draws loopFPS frames a second, not one a refresh: each frame recomposites
// the whole window, and a spinner at 120 Hz kept a 4K screen's GPU busy
// (Discord: infintyhacks). Behind another app it draws loopFPSBackground.
// A move that ends still draws one a refresh.
func TestLoopFrameRate(t *testing.T) {
	count := func(t *testing.T, focused bool, view func(c *Context)) int {
		t.Helper()
		frames := 0
		tt := NewTester(func(c *Context) {
			frames++
			view(c)
		}, 200, 100)
		tt.SetRefreshRate(120)
		tt.SetFocused(focused)
		tt.Frame()
		frames = 0
		tt.Advance(time.Second)
		return frames
	}
	spin := func(c *Context) { Box(c.Key("s")).Size(10, 10).Rotate(Box(c.Key("t")).Spin("spin", time.Second)) }
	if n := count(t, true, spin); n < loopFPS-2 || n > loopFPS+2 {
		t.Errorf("a spinner built %d frames in a second, want about %d", n, loopFPS)
	}
	if n := count(t, false, spin); n < loopFPSBackground-2 || n > loopFPSBackground+2 {
		t.Errorf("a spinner behind another app built %d frames in a second, want about %d", n, loopFPSBackground)
	}
	bob := func(c *Context) {
		b := Box(c.Key("b")).Size(10, 10)
		b.Translate(0, b.Keyframes("y", []Keyframe{{Value: 0}, {At: 500 * time.Millisecond, Value: 4}}, KeyframeOptions{Repeat: RepeatForever}))
	}
	if n := count(t, true, bob); n < loopFPS-2 || n > loopFPS+2 {
		t.Errorf("keyframes repeating for ever built %d frames in a second, want about %d", n, loopFPS)
	}
	var tgt float32
	frames := 0
	tt := NewTester(func(c *Context) {
		frames++
		b := Box(c.Key("m")).Size(10, 10)
		b.Translate(b.Animate("x", tgt, 2*time.Second), 0)
	}, 200, 100)
	tt.SetRefreshRate(120)
	tt.Frame()
	tgt = 200
	tt.Frame()
	frames = 0
	tt.Advance(time.Second)
	if frames < 100 {
		t.Errorf("a move that ends built %d frames in a second at 120 Hz, want one a refresh", frames)
	}
}
