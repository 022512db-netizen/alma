package app

import (
	"testing"
	"time"
)

// A side chat's composer beside the thread's keeps its own caret: with one
// shared state the composer built last decided for both, and the main
// composer's caret was gone while it had focus (X: @qsx08148863).
func TestCzCaretPerComposer(t *testing.T) {
	a := &App{}
	defer func() {
		czCaretsMu.Lock()
		delete(czCarets, a)
		czCaretsMu.Unlock()
	}()
	t0 := time.Unix(1000, 0)
	frame := func(i int) time.Time { return t0.Add(time.Duration(i) * 16 * time.Millisecond) }

	main := a.czCaretFor("thread:t1", frame(0))
	main.placed, main.visible, main.caret = true, true, 5
	side := a.czCaretFor("side:t1", frame(0))
	if side == main || side.placed {
		t.Fatalf("the side composer shares the main one's caret")
	}
	side.placed, side.visible = true, false // the side pane has no focus

	for i := 1; i < 4; i++ { // both built every frame
		if m := a.czCaretFor("thread:t1", frame(i)); m != main || !m.placed || !m.visible || m.caret != 5 {
			t.Fatalf("frame %d: the main caret was reset by the side composer: %+v", i, m)
		}
		a.czCaretFor("side:t1", frame(i))
	}

	// A composer not built for a frame (a thread switched away and back)
	// starts over.
	a.czCaretFor("thread:t1", frame(5))
	a.czCaretFor("thread:t1", frame(6))
	if s := a.czCaretFor("side:t1", frame(7)); s.placed {
		t.Fatalf("a composer back after frames away kept its old placement")
	}
}
