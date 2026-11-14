package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func swipeRun(s *swipeState, evs []ui.InputEvent, can bool) (took []bool, nav int) {
	t0 := time.Unix(1_800_000_000, 0)
	for i, ev := range evs {
		ev.Kind, ev.Precise = ui.InputScroll, true
		if ev.Time.IsZero() {
			ev.Time = t0.Add(time.Duration(i) * 16 * time.Millisecond)
		}
		tk, n := s.feed(ev, func(bool) bool { return can })
		took = append(took, tk)
		if n != 0 {
			nav = n
		}
	}
	return took, nav
}

func steps(n int, dx, dy float32) []ui.InputEvent {
	out := make([]ui.InputEvent, n)
	for i := range out {
		out[i] = ui.InputEvent{DX: dx, DY: dy}
	}
	return out
}

func TestUx11Swipe(t *testing.T) {
	// Fingers move right (DX < 0) far enough, then lift: back.
	var s swipeState
	evs := append(steps(28, -5, 0.25), ui.InputEvent{})
	took, nav := swipeRun(&s, evs, true)
	if nav != -1 || took[0] || !took[5] {
		t.Fatalf("back: nav=%d took=%v", nav, took)
	}
	// Not far enough: nothing.
	s = swipeState{}
	if _, nav = swipeRun(&s, append(steps(5, -10, 0), ui.InputEvent{}), true); nav != 0 {
		t.Fatalf("short swipe navigated %d", nav)
	}
	// Forward, released by momentum after the lift.
	s = swipeState{}
	evs = append(steps(14, 10, 0), ui.InputEvent{DX: 8, Momentum: true})
	if _, nav = swipeRun(&s, evs, true); nav != 1 {
		t.Fatalf("forward: nav=%d", nav)
	}
	// Vertical scrolling stays scrolling.
	s = swipeState{}
	if took, nav = swipeRun(&s, append(steps(20, -3, 12), ui.InputEvent{}), true); nav != 0 || took[10] {
		t.Fatalf("vertical: nav=%d took=%v", nav, took)
	}
	// A sideways scroller under the pointer keeps its swipe.
	s = swipeState{}
	evs = steps(14, -10, 0)
	for i := range evs {
		evs[i].ScrollsX = true
	}
	if took, nav = swipeRun(&s, append(evs, ui.InputEvent{}), true); nav != 0 || took[5] {
		t.Fatalf("scroller: nav=%d", nav)
	}
	// Nowhere to go: not taken.
	s = swipeState{}
	if took, nav = swipeRun(&s, append(steps(14, -10, 0), ui.InputEvent{}), false); nav != 0 || took[5] {
		t.Fatalf("no history: nav=%d", nav)
	}
	// A mouse's tilt wheel (not precise) is never a swipe.
	s = swipeState{}
	ev := ui.InputEvent{Kind: ui.InputScroll, DX: -40, Time: time.Unix(1, 0)}
	if tk, _ := s.feed(ev, func(bool) bool { return true }); tk {
		t.Fatal("wheel taken")
	}
}

func TestUx11MomentumTail(t *testing.T) {
	if !swipeMomentumTail([]float32{20, 17, 14.5, 12.3, 10.5}) {
		t.Fatal("decay not seen")
	}
	if swipeMomentumTail([]float32{10, 12, 9, 11, 10}) {
		t.Fatal("finger noise taken as momentum")
	}
}
