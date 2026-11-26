package ui

import (
	"testing"
	"time"

	"github.com/egoist/mygo/internal/platform"
)

// gestureFixture is a sidebar list on the left and a conversation list
// on the right, both able to scroll either way.
func gestureFixture(t *testing.T) (tt *Tester, side, chat *ListState) {
	t.Helper()
	side, chat = &ListState{}, &ListState{}
	tt = NewTester(func(c *Context) {
		Row(c).Size(600, 300).Children(func() {
			List(c.Key("side"), side, 60, func(i int) {
				Box(c.Key(i)).Height(40).FillWidth()
			}).Width(200).Height(300)
			List(c.Key("chat"), chat, 60, func(i int) {
				Box(c.Key(i)).Height(40).FillWidth()
			}).Width(400).Height(300)
		})
	}, 600, 300)
	for i := 0; i < 3; i++ {
		tt.Frame()
	}
	side.ScrollTo(20, Start)
	chat.ScrollTo(20, Start)
	tt.Frame()
	tt.Frame()
	return tt, side, chat
}

// phased sends a touchpad scroll event of phase at (x, y), as macOS
// reports one, and lets a frame of time pass.
func phased(tt *Tester, x, y, dy float32, phase platform.ScrollPhase) {
	tt.send(platform.SurfaceEvent{Kind: platform.PointerScroll, X: float64(x), Y: float64(y), DY: float64(dy), Precise: true,
		Momentum: phase == platform.ScrollPhaseMomentum || phase == platform.ScrollPhaseMomentumEnded, Phase: phase})
	tt.Advance(8 * time.Millisecond)
	tt.Frame()
}

// A swipe through the conversation that the pointer leaves for the
// sidebar while it coasts goes on scrolling the conversation, the same
// way, and never the sidebar, as NSScrollView latches a gesture; the next
// swipe, begun over the sidebar, scrolls the sidebar.
func TestScrollGestureLatchedThroughMomentum(t *testing.T) {
	tt, side, chat := gestureFixture(t)
	sideAt := side.Offset()
	tt.Move(400, 150)
	tt.Frame()
	phased(tt, 400, 150, 0, platform.ScrollPhaseBegan)
	for i := 0; i < 5; i++ {
		phased(tt, 400, 150, 20, platform.ScrollPhaseChanged)
	}
	phased(tt, 400, 150, 0, platform.ScrollPhaseEnded)
	last := chat.Offset()
	if last <= 800 {
		t.Fatalf("the swipe did not scroll the conversation: %.1f", last)
	}
	// It coasts while the pointer moves left over the sidebar.
	x := float32(400)
	for i := 0; i < 20; i++ {
		x = max(x-20, 100)
		tt.Move(x, 150)
		phased(tt, x, 150, 10, platform.ScrollPhaseMomentum)
		if side.Offset() != sideAt {
			t.Fatalf("momentum event %d scrolled the sidebar: %.1f, was %.1f", i, side.Offset(), sideAt)
		}
		if chat.Offset() < last {
			t.Fatalf("momentum event %d took the conversation back: %.1f after %.1f", i, chat.Offset(), last)
		}
		last = chat.Offset()
	}
	if last <= 1000 {
		t.Fatalf("the momentum did not go on scrolling the conversation: %.1f", last)
	}
	phased(tt, 100, 150, 0, platform.ScrollPhaseMomentumEnded)
	// A new swipe over the sidebar scrolls the sidebar.
	phased(tt, 100, 150, 0, platform.ScrollPhaseBegan)
	phased(tt, 100, 150, 20, platform.ScrollPhaseChanged)
	if side.Offset() != sideAt+20 {
		t.Fatalf("a swipe begun over the sidebar scrolled it to %.1f, want %.1f", side.Offset(), sideAt+20)
	}
	if chat.Offset() != last {
		t.Fatalf("a swipe begun over the sidebar scrolled the conversation: %.1f, was %.1f", chat.Offset(), last)
	}
}

// Fingers touching down while a gesture coasts stop it and begin the next
// one, which goes to what is under the pointer then.
func TestScrollGestureTouchDownBeginsAnew(t *testing.T) {
	tt, side, chat := gestureFixture(t)
	sideAt := side.Offset()
	phased(tt, 400, 150, 0, platform.ScrollPhaseBegan)
	phased(tt, 400, 150, 20, platform.ScrollPhaseChanged)
	phased(tt, 400, 150, 0, platform.ScrollPhaseEnded)
	phased(tt, 400, 150, 10, platform.ScrollPhaseMomentum)
	tt.Move(100, 150)
	phased(tt, 100, 150, 0, platform.ScrollPhaseBegan) // may begin
	chatAt := chat.Offset()
	phased(tt, 100, 150, -20, platform.ScrollPhaseChanged)
	if side.Offset() != sideAt-20 {
		t.Fatalf("the new gesture over the sidebar scrolled it to %.1f, want %.1f", side.Offset(), sideAt-20)
	}
	if chat.Offset() != chatAt {
		t.Fatalf("the new gesture scrolled the conversation: %.1f, was %.1f", chat.Offset(), chatAt)
	}
}

// A gesture begun over a conversation at its end, which nothing moves,
// still holds to it: its coasting over the sidebar moves nothing.
func TestScrollGestureAtEndHoldsToo(t *testing.T) {
	tt, side, chat := gestureFixture(t)
	sideAt := side.Offset()
	chat.ScrollTo(59, End)
	tt.Frame()
	tt.Frame()
	end := chat.Offset()
	phased(tt, 400, 150, 0, platform.ScrollPhaseBegan)
	phased(tt, 400, 150, 20, platform.ScrollPhaseChanged)
	phased(tt, 400, 150, 0, platform.ScrollPhaseEnded)
	tt.Move(100, 150)
	for i := 0; i < 5; i++ {
		phased(tt, 100, 150, 10, platform.ScrollPhaseMomentum)
	}
	if side.Offset() != sideAt {
		t.Fatalf("the coasting moved the sidebar: %.1f, was %.1f", side.Offset(), sideAt)
	}
	if chat.Offset() != end {
		t.Fatalf("the conversation moved past its end: %.1f, was %.1f", chat.Offset(), end)
	}
}

// Without phases, as a mouse wheel and other platforms scroll, a scroll
// goes to what is under a pointer that moved, as before.
func TestScrollUnphasedFollowsPointer(t *testing.T) {
	tt, side, chat := gestureFixture(t)
	sideAt, chatAt := side.Offset(), chat.Offset()
	tt.Scroll(400, 150, 0, 20)
	tt.Advance(8 * time.Millisecond)
	tt.Frame()
	if chat.Offset() != chatAt+20 {
		t.Fatalf("the conversation scrolled to %.1f, want %.1f", chat.Offset(), chatAt+20)
	}
	tt.Move(100, 150)
	tt.Scroll(100, 150, 0, 20)
	tt.Frame()
	if side.Offset() != sideAt+20 {
		t.Fatalf("the sidebar scrolled to %.1f, want %.1f", side.Offset(), sideAt+20)
	}
}

// A phased gesture whose end went missing holds no longer than
// scrollGestureStale: what comes after a long pause goes to the pointer.
func TestScrollGestureStale(t *testing.T) {
	tt, side, _ := gestureFixture(t)
	sideAt := side.Offset()
	phased(tt, 400, 150, 0, platform.ScrollPhaseBegan)
	phased(tt, 400, 150, 20, platform.ScrollPhaseChanged)
	tt.Move(100, 150)
	tt.Advance(2 * scrollGestureStale)
	phased(tt, 100, 150, 20, platform.ScrollPhaseChanged)
	if side.Offset() != sideAt+20 {
		t.Fatalf("the sidebar scrolled to %.1f, want %.1f", side.Offset(), sideAt+20)
	}
}
