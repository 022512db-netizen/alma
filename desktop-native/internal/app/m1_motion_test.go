package app

import (
	"math"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func m1Near(a, b float32) bool { return math.Abs(float64(a-b)) < 1e-3 }

func TestM1PausedClock(t *testing.T) {
	t0 := time.Unix(1000, 0)
	st := &m1PausedClock{at: t0}
	if r := m1PausedRan(st, t0.Add(300*time.Millisecond), true); r != 300*time.Millisecond {
		t.Fatalf("ran %v", r)
	}
	// Paused for 5s: the clock holds.
	m1PausedRan(st, t0.Add(400*time.Millisecond), false)
	if r := m1PausedRan(st, t0.Add(5*time.Second), false); r != 400*time.Millisecond {
		t.Fatalf("paused ran %v", r)
	}
	// Resumed: it goes on from where it stopped, no jump.
	m1PausedRan(st, t0.Add(6*time.Second), true)
	if r := m1PausedRan(st, t0.Add(6*time.Second+100*time.Millisecond), true); r != 500*time.Millisecond {
		t.Fatalf("resumed ran %v", r)
	}
}

func TestM1Breathe(t *testing.T) {
	// breathe: 0%/100% spread 0 at .35, 50% spread 4 at .12.
	if s, a := m1BreatheAt(0); !m1Near(s, 0) || !m1Near(a, .35) {
		t.Fatalf("0%%: %v %v", s, a)
	}
	if s, a := m1BreatheAt(.5); !m1Near(s, 4) || !m1Near(a, .12) {
		t.Fatalf("50%%: %v %v", s, a)
	}
	if s, _ := m1BreatheAt(.25); !m1Near(s, 2) { // ease-in-out is symmetric
		t.Fatalf("25%%: %v", s)
	}
}

func TestM1PingKeepsStartById(t *testing.T) {
	b := &m1PingBook{ids: map[string]m1PingSeen{}}
	t0 := time.Unix(1000, 0)
	if s := b.start("a", t0); !s.Equal(t0) {
		t.Fatal("first start")
	}
	// Rendered in the next build, elsewhere in the layout: same start.
	t1 := t0.Add(16 * time.Millisecond)
	b.start("b", t1)
	if s := b.start("a", t1); !s.Equal(t0) {
		t.Fatal("a moved and restarted")
	}
	// Gone for a build, then back: it remounts and starts anew.
	t2 := t1.Add(16 * time.Millisecond)
	b.start("b", t2)
	t3 := t2.Add(16 * time.Millisecond)
	if s := b.start("a", t3); !s.Equal(t3) {
		t.Fatal("a remount kept its old start")
	}
}

func TestM1RevealTiming(t *testing.T) {
	// The last block (after 0) starts at once, the 4th from the end 200ms later.
	if k, ok := m1RevealAt(0, 0); k != 0 || !ok {
		t.Fatal("start")
	}
	if k, ok := m1RevealAt(150*time.Millisecond, 3); k != 0 || !ok {
		t.Fatal("delay holds the first keyframe")
	}
	if _, ok := m1RevealAt(700*time.Millisecond, 3); ok {
		t.Fatal("done after 200+500ms")
	}
	if _, ok := m1RevealAt(699*time.Millisecond, 3); !ok {
		t.Fatal("ended early")
	}
	k, _ := m1RevealAt(250*time.Millisecond, 0)
	if want := m1RevealEase(.5); !m1Near(k, want) {
		t.Fatalf("mid %v want %v", k, want)
	}
}

func TestM1TitleTypewriter(t *testing.T) {
	t0 := time.Unix(1000, 0)
	s := &m1TitleAnim{shown: "New Chat", newTitle: "Hi"}
	s.begin(t0)
	if s.phase != m1TitleDeleting {
		t.Fatal("not deleting")
	}
	// 8 characters at 85ms: 680ms of deleting, easeInQuart.
	// At 3/4: Math.round(8 * (1 - .75⁴)) = 5.
	s.step(t0.Add(510 * time.Millisecond))
	if s.shown != "New C" {
		t.Fatalf("three quarters %q", s.shown)
	}
	s.step(t0.Add(680 * time.Millisecond))
	if s.phase != m1TitleTyping || s.shown != "" {
		t.Fatalf("after delete %v %q", s.phase, s.shown)
	}
	// 2 characters at 95ms, easeOutQuart.
	s.step(t0.Add(680*time.Millisecond + 95*time.Millisecond))
	if s.shown != "H" && s.shown != "Hi" {
		t.Fatalf("typing %q", s.shown)
	}
	s.step(t0.Add(680*time.Millisecond + 190*time.Millisecond))
	if s.phase != m1TitleIdle || s.shown != "Hi" {
		t.Fatalf("done %v %q", s.phase, s.shown)
	}
}

func TestM1SwipeRules(t *testing.T) {
	// Up follows the pointer; down is damped by 1/(1.5+|d|/20).
	if a := m1SwipeAmount(-30); a != -30 {
		t.Fatalf("up %v", a)
	}
	if a := m1SwipeAmount(30); !m1Near(a, 30/(1.5+1.5)) {
		t.Fatalf("down %v", a)
	}
	if !m1SwipeDismisses(-45, time.Second) || m1SwipeDismisses(-44, time.Second) {
		t.Fatal("threshold")
	}
	// 12px in 100ms is .12px/ms > .11.
	if !m1SwipeDismisses(-12, 100*time.Millisecond) || m1SwipeDismisses(-11, 100*time.Millisecond) {
		t.Fatal("velocity")
	}
}

func m1ToastTester(t *testing.T) (*App, *ui.Tester, ui.Rect) {
	t.Helper()
	a, _ := liveApp()
	tt := ui.NewTester(a.View, 1280, 820)
	tt.Frame()
	a.showToast("Swipe me")
	tt.Frame()
	tt.Advance(time.Second)
	tt.Frame()
	r, ok := tt.Find("Swipe me")
	if !ok {
		t.Fatalf("no toast: %v", tt.Texts())
	}
	return a, tt, r
}

func TestM1ToastSwipeUpDismisses(t *testing.T) {
	a, tt, r := m1ToastTester(t)
	x, y := r.X+r.W/2, r.Y+r.H/2
	tt.Press(x, y)
	tt.Frame()
	for i := 1; i <= 6; i++ {
		tt.Advance(16 * time.Millisecond)
		tt.Move(x, y-float32(i)*10)
		tt.Frame()
	}
	tt.Release(x, y-60)
	tt.Frame()
	if len(a.toasts) != 1 || a.toasts[0].removed.IsZero() {
		t.Fatal("a 60px swipe up did not dismiss the toast")
	}
	// swipe-out-up then TIME_BEFORE_UNMOUNT: gone after 200ms.
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	if len(a.toasts) != 0 {
		t.Fatal("the swiped toast stayed mounted")
	}
}

func TestM1ToastSlowSmallSwipeSnapsBack(t *testing.T) {
	a, tt, r := m1ToastTester(t)
	x, y := r.X+r.W/2, r.Y+r.H/2
	tt.Press(x, y)
	tt.Frame()
	for i := 1; i <= 3; i++ {
		tt.Advance(200 * time.Millisecond)
		tt.Move(x, y-float32(i)*10)
		tt.Frame()
	}
	// 30px over 600ms: under 45 and .05px/ms.
	tt.Release(x, y-30)
	tt.Frame()
	if len(a.toasts) != 1 || !a.toasts[0].removed.IsZero() {
		t.Fatal("a slow 30px swipe dismissed the toast")
	}
}

func TestM1CaretTypedMove(t *testing.T) {
	s := &czCaretState{}
	t0 := time.Unix(1000, 0)
	// The first keystroke: nothing to predict from, it glides with a trail.
	if m := m1CaretTypedMove(s, "", "a", t0); m != czMovePointer {
		t.Fatalf("first %v", m)
	}
	// Fast typing (< 120ms): predicted, snapped, no trail.
	if m := m1CaretTypedMove(s, "a", "ab", t0.Add(80*time.Millisecond)); m != czMoveTyped {
		t.Fatalf("fast %v", m)
	}
	// Slow typing: glide and trail.
	if m := m1CaretTypedMove(s, "ab", "abc", t0.Add(400*time.Millisecond)); m != czMovePointer {
		t.Fatalf("slow %v", m)
	}
	// Backspace, slowly: a caret key, snap with a trail.
	if m := m1CaretTypedMove(s, "abc", "ab", t0.Add(900*time.Millisecond)); m != czMoveKey {
		t.Fatalf("backspace %v", m)
	}
	// A fast newline is not predicted.
	if m := m1CaretTypedMove(s, "ab", "ab\n", t0.Add(950*time.Millisecond)); m == czMoveTyped {
		t.Fatal("newline predicted")
	}
}

func TestM1SubFlip(t *testing.T) {
	trig := ui.Rect{X: 500, Y: 100, W: 170, H: 26}
	// Fits on the right: stays, slides in from the left.
	if x, dx, left := m1SubFlip(1280, 104, 674, trig); x != 674 || dx != -slide || left {
		t.Fatalf("right %v %v %v", x, dx, left)
	}
	// No room on the right: flips to the left of the trigger, mirrored.
	if x, dx, left := m1SubFlip(720, 104, 674, trig); !m1Near(x, 500-4-104) || dx != slide || !left {
		t.Fatalf("left %v %v %v", x, dx, left)
	}
	// Neither fits: the side that overflows less (here the left, by 104
	// against 574 on the right).
	if x, _, left := m1SubFlip(700, 600, 674, trig); x != -104 || !left {
		t.Fatalf("best fit %v %v", x, left)
	}
}

func TestM1StreamCursorPulse(t *testing.T) {
	if op, sy := m1StreamCursorAt(0); !m1Near(op, .4) || !m1Near(sy, 1) {
		t.Fatalf("0%%: %v %v", op, sy)
	}
	if op, sy := m1StreamCursorAt(.5); !m1Near(op, .9) || !m1Near(sy, 1.05) {
		t.Fatalf("50%%: %v %v", op, sy)
	}
	if op, _ := m1StreamCursorAt(.25); !m1Near(op, .65) { // ease-in-out is symmetric
		t.Fatalf("25%%: %v", op)
	}
}
