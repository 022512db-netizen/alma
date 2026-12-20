package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// A delta asks for a frame only for a chat the last frame drew: a frame
// drawing chat a then chat b leaves a out of sight, and a frame drawing
// no chat at all (Settings) keeps the last set rather than calling every
// chat out of sight.
func TestSfOnScreen(t *testing.T) {
	a := &App{}
	if !a.sfOnScreen("x") {
		t.Fatal("before any chat drew, a delta should redraw")
	}
	show := "a"
	tt := ui.NewTester(func(c *ui.Context) {
		if show != "" {
			a.sfDrawn(c, show)
		}
	}, 200, 100)
	tt.Frame()
	if !a.sfOnScreen("a") || a.sfOnScreen("b") {
		t.Fatalf("after a frame drew a: on screen a=%v b=%v, want true false", a.sfOnScreen("a"), a.sfOnScreen("b"))
	}
	show = "b"
	tt.Frame()
	if a.sfOnScreen("a") || !a.sfOnScreen("b") {
		t.Fatalf("after a frame drew b: on screen a=%v b=%v, want false true", a.sfOnScreen("a"), a.sfOnScreen("b"))
	}
	show = ""
	tt.Frame()
	if !a.sfOnScreen("b") {
		t.Fatal("a frame that drew no chat dropped b")
	}
}

// A reply streaming on screen draws at most sfStreamFPS frames a second,
// not one a refresh: its words fade in, its blocks appear and the chat's
// end glides at that pace. Checked here with a cap of 60 on a 120 Hz
// display (the default is 120, the display's own rate).
func TestStreamFramesOn120Hz(t *testing.T) {
	count := func(fps float32) int {
		old := sfStreamFPS
		defer func() { sfStreamFPS = old }()
		a := New()
		a.BenchStreamFPS(fps)
		a.BenchLoad(6)
		frames := 0
		tt := ui.NewTester(func(c *ui.Context) { frames++; a.View(c) }, 1100, 760)
		tt.SetRefreshRate(120)
		tt.Frame()
		words := BenchWords()
		frames = 0
		for i := 0; i < 40; i++ { // 2 s, three words every 50 ms
			a.BenchStream(i+1, words[(3*i)%len(words)]+words[(3*i+1)%len(words)]+words[(3*i+2)%len(words)])
			tt.Advance(50 * time.Millisecond)
		}
		return frames / 2
	}
	full, capped := count(0), count(60)
	t.Logf("frames a second at 120 Hz: uncapped %d, sfStreamFPS=60 %d", full, capped)
	if capped > 70 {
		t.Errorf("a reply streaming at 120 Hz drew %d frames a second, want about 60 (uncapped %d)", capped, full)
	}
}
