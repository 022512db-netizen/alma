//go:build !js

package herdr

import (
	"testing"
	"time"
)

// z4ShareFrame is a native frame that knows how much of it changed.
type z4ShareFrame struct{ share float64 }

func (z4ShareFrame) Size() (int, int)        { return 1920, 1080 }
func (z4ShareFrame) Retain()                 {}
func (z4ShareFrame) Release()                {}
func (f z4ShareFrame) ChangedShare() float64 { return f.share }

// TestZ4RTCSmallChange: a picture that changed in a sliver of it (a caret,
// a spinner, a clock) goes at a few a second, and starts no refinement;
// real motion keeps the preset's rate, and so does a small change right
// after the phone's input (the echo its user waits for). A small change
// that replaced a big one not yet sent is not small.
func TestZ4RTCSmallChange(t *testing.T) {
	now := time.Now()
	s := &Z4RTCSend{wake: make(chan struct{}, 1), bitrate: 4_000_000, opts: Z4RTCOptions{FPS: 60}}
	s.FrameNative(z4ShareFrame{0.0002})
	if small, gap := s.frameGap(false, now); !small || gap != z4SmallGap {
		t.Fatalf("caret: small %v gap %v", small, gap)
	}
	s.FrameNative(z4ShareFrame{0.4})
	if small, gap := s.frameGap(false, now); small || gap != time.Second/60 {
		t.Fatalf("scroll: small %v gap %v", small, gap)
	}
	// The caret after the scroll, before either went: the scroll's change
	// is still to send.
	s.FrameNative(z4ShareFrame{0.0002})
	if small, _ := s.frameGap(false, now); small {
		t.Fatal("a small change swallowed a big one not yet sent")
	}
	s.fresh = false // sent
	s.FrameNative(z4ShareFrame{0.0002})
	if small, _ := s.frameGap(false, now); !small {
		t.Fatal("caret after the sent scroll: not small")
	}
	// Unknown change (a capture that can't tell): the preset's rate.
	s.fresh = false
	s.FrameNative(z4ShareFrame{-1})
	if small, _ := s.frameGap(false, now); small {
		t.Fatal("an unknown change taken as small")
	}
	// Right after the phone's input: full rate.
	s.fresh = false
	s.FrameNative(z4ShareFrame{0.0002})
	s.inputAt = now.Add(-time.Second)
	if small, gap := s.frameGap(false, now); !small || gap != time.Second/60 {
		t.Fatalf("echo of input: small %v gap %v", small, gap)
	}
	s.inputAt = now.Add(-z4SmallInputGrace)
	if _, gap := s.frameGap(false, now); gap != z4SmallGap {
		t.Fatalf("input long ago: gap %v", gap)
	}
	// A key frame wanted is never held back.
	s.key = true
	if small, gap := s.frameGap(false, now); small || gap != time.Second/60 {
		t.Fatalf("key frame: small %v gap %v", small, gap)
	}
	s.key = false
	// A big picture starts refinement; a small change after it leaves the
	// refinement as it was, and its frame counts neither as a gain nor as
	// a pass that added nothing.
	s.fresh = true
	s.planRefine(now, false, false, false)
	end, gain := s.refineEnd, s.refineGain
	s.noteOut(300_000, false, now)
	s.fresh = true
	later := now.Add(5 * time.Second)
	s.planRefine(later, false, true, false)
	if s.refineEnd != end || s.refineGain != gain {
		t.Fatal("a small change started refinement over")
	}
	s.noteOut(900, false, later)
	if s.refineGain != now || s.refineIdle != 0 || s.refineDry != 0 {
		t.Fatalf("a small change booked as refinement: gain %v idle %d dry %d", s.refineGain.Sub(now), s.refineIdle, s.refineDry)
	}
	// Once refinement is done, a blinking caret doesn't start it again.
	s.refineEnd = time.Time{}
	for i := range 20 {
		s.fresh = true
		at := later.Add(time.Duration(i) * 500 * time.Millisecond)
		s.planRefine(at, false, true, false)
		s.noteOut(700, false, at)
		if s.refineOn(at.Add(z4RefineAfter)) {
			t.Fatalf("blink %d restarted refinement", i)
		}
	}
	// Before: every blink started a new 30 s window of passes.
}

// TestZ4RTCRefineBacksOff: passes that add nothing come further and
// further apart (100 ms … 1.6 s); one that adds brings them back; a
// picture that keeps adding past z4RefineMaxAdds is done.
func TestZ4RTCRefineBacksOff(t *testing.T) {
	now := time.Now()
	s := &Z4RTCSend{wake: make(chan struct{}, 1), bitrate: 1_000_000, opts: Z4RTCOptions{FPS: 30}}
	s.fresh = true
	s.planRefine(now, false, false, false)
	s.noteOut(629_014, true, now)
	s.refining = true
	var gaps []time.Duration
	for range 7 {
		s.planRefine(now, true, false, false)
		gaps = append(gaps, s.refineAt.Sub(now))
		s.out(nil, false) // the encoder skipped the pass
	}
	want := []time.Duration{100, 200, 400, 800, 1600, 1600, 1600}
	for i, g := range gaps {
		if g != want[i]*time.Millisecond {
			t.Fatalf("pass gaps %v, want %v ms", gaps, want)
		}
	}
	s.noteOut(4_000, false, now) // a pass that added
	s.planRefine(now, true, false, false)
	if g := s.refineAt.Sub(now); g != z4RefineEvery {
		t.Fatalf("after a pass that added: %v", g)
	}
	s.noteOut(100, false, now) // added nothing
	s.planRefine(now, true, false, false)
	if g := s.refineAt.Sub(now); g != 2*z4RefineEvery {
		t.Fatalf("after a pass under %d bytes: %v", z4RefineDoneBytes, g)
	}
	// Passes 10 a second for 30 s used to be possible on a noisy source.
	for range z4RefineMaxAdds {
		s.noteOut(4_000, false, now)
	}
	if s.refineOn(now.Add(time.Second)) {
		t.Fatal("refined on past z4RefineMaxAdds passes that added")
	}
	// A new picture starts it over.
	s.refining, s.fresh = false, true
	s.planRefine(now, false, false, false)
	s.noteOut(300_000, false, now)
	if !s.refineOn(now.Add(time.Second)) || s.refineDry != 0 || s.refineAdds != 0 {
		t.Fatalf("a new picture's refinement: dry %d adds %d", s.refineDry, s.refineAdds)
	}
}

// TestZ4RTCViewerHidden: nothing is refined for a viewer that doesn't
// look; when it looks again its key frame is refined as usual.
func TestZ4RTCViewerHidden(t *testing.T) {
	now := time.Now()
	s := &Z4RTCSend{wake: make(chan struct{}, 1), bitrate: 4_000_000, opts: Z4RTCOptions{FPS: 30}}
	s.fresh = true
	s.planRefine(now, false, false, false)
	s.noteOut(300_000, true, now)
	if !s.refineOn(now.Add(time.Second)) {
		t.Fatal("no refinement to begin with")
	}
	s.SetViewerHidden(true)
	if s.refineOn(now.Add(time.Second)) {
		t.Fatal("refining for a hidden viewer")
	}
	s.fresh = true
	s.planRefine(now, false, false, false)
	if !s.refineEnd.IsZero() || s.refineOn(now.Add(time.Second)) {
		t.Fatal("a new picture started refinement for a hidden viewer")
	}
	s.SetViewerHidden(false)
	s.planRefine(now, false, false, true) // its key frame (ForceKeyframe)
	s.noteOut(300_000, true, now)
	if !s.refineOn(now.Add(time.Second)) {
		t.Fatal("no refinement once the viewer looks again")
	}
}
