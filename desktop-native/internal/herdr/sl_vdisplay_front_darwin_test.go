package herdr

import (
	"fmt"
	"sync"
	"testing"
	"time"
)

func TestSlVDFrontToMove(t *testing.T) {
	vd := slCGRect{-1170, 0, 1170, 2532}
	main := func(id uint32, w, h float64) slVDWindow {
		return slVDWindow{pid: 9, id: id, bounds: slCGRect{100, 100, w, h}}
	}
	// Front to back: a small panel, then a real window.
	w, ok := slVDFrontToMove([]slVDWindow{main(1, 200, 80), main(2, 1200, 800), main(3, 900, 600)}, vd)
	if !ok || w.id != 2 {
		t.Fatalf("got %v %v, want window 2", w, ok)
	}
	// One on the display already: nothing moves.
	on := slVDWindow{pid: 4, id: 5, bounds: slCGRect{-1000, 100, 600, 800}}
	if _, ok := slVDFrontToMove([]slVDWindow{main(2, 1200, 800), on}, vd); ok {
		t.Fatal("moved a window though one is on the display")
	}
	if _, ok := slVDFrontToMove(nil, vd); ok {
		t.Fatal("moved a window out of none")
	}
}

func TestSlVDPlaceOnto(t *testing.T) {
	vd := slCGRect{-1740, 0, 1740, 1072}
	big := slVDWindow{pid: 9, id: 2, bounds: slCGRect{100, 100, 2400, 1400}}
	small := slVDWindow{pid: 9, id: 3, bounds: slCGRect{200, 200, 600, 400}}
	on := slVDWindow{pid: 4, id: 5, bounds: slCGRect{-1500, 100, 600, 800}}
	wins := []slVDWindow{on, big, small}
	// Bigger than the display: cut to it, under the menu bar.
	if w, f, ok := slVDPlaceOnto(wins, 2, vd); !ok || w.pid != 9 || f != (slCGRect{-1740, 25, 1740, 1047}) {
		t.Fatalf("big: %v %v %v", w, f, ok)
	}
	// Smaller: its own size, centred.
	if _, f, ok := slVDPlaceOnto(wins, 3, vd); !ok || f != (slCGRect{-1740 + 570, 25 + 323.5, 600, 400}) {
		t.Fatalf("small: %v %v", f, ok)
	}
	// On it already, or gone: nothing moves.
	if _, _, ok := slVDPlaceOnto(wins, 5, vd); ok {
		t.Fatal("moved a window already on the display")
	}
	if _, _, ok := slVDPlaceOnto(wins, 77, vd); ok {
		t.Fatal("moved a window not on screen")
	}
}

// fakeFront is a Mac for slVDBringFrontWith on a clock of its own.
type fakeFront struct {
	t        time.Time
	online   func(at time.Duration) bool
	bounds   func(at time.Duration) slCGRect
	trusted  func(at time.Duration) bool
	wins     []slVDWindow
	asked    int
	moved    map[int32]map[uint32]slCGRect
	start    time.Time
	lastLine string
}

func (f *fakeFront) env() slVDFrontEnv {
	f.start = f.t
	at := func() time.Duration { return f.t.Sub(f.start) }
	return slVDFrontEnv{
		online:  func(uint32) bool { return f.online(at()) },
		bounds:  func(uint32) slCGRect { return f.bounds(at()) },
		trusted: func() bool { return f.trusted(at()) },
		ask:     func() { f.asked++ },
		windows: func() []slVDWindow { return f.wins },
		move: func(pid int32, frames map[uint32]slCGRect) {
			if f.moved == nil {
				f.moved = map[int32]map[uint32]slCGRect{}
			}
			f.moved[pid] = frames
		},
		sleep: func(d time.Duration) { f.t = f.t.Add(d) },
		now:   func() time.Time { return f.t },
		logf:  func(format string, args ...any) { f.lastLine = fmt.Sprintf(format, args...) },
	}
}

// X: @Orz_C — the display came, the phone saw only the wallpaper: Alma
// had no Accessibility (the phone's taps go through Alma Computer Use,
// which has its own), and this process still saw the display where macOS
// first put it. Now it asks, waits for the grant, and moves the front
// window to where the helper put the display.
func TestSlVDBringFrontAsksForAccessibilityAndUsesTheHelpersPlace(t *testing.T) {
	slVDAsked = sync.Once{}
	d := SlVirtualDisplayInfo{ID: 9, X: -1234, Y: 0, Width: 1234, Height: 1200, Scale: 2}
	at := slCGRect{d.X, d.Y, d.Width, d.Height}
	f := &fakeFront{
		t:       time.Unix(0, 0),
		online:  func(at time.Duration) bool { return at >= 300*time.Millisecond },
		bounds:  func(time.Duration) slCGRect { return slCGRect{1512, 0, 1234, 1200} }, // never caught up
		trusted: func(at time.Duration) bool { return at >= 20*time.Second },
		wins: []slVDWindow{
			{pid: 3, id: 30, bounds: slCGRect{500, 400, 520, 200}}, // a small alert in front
			{pid: 4, id: 40, bounds: slCGRect{400, 120, 860, 700}}, // the window to move
		},
	}
	slVDBringFrontWith(d, f.env())
	if f.asked != 1 {
		t.Fatalf("asked for Accessibility %d times, want once", f.asked)
	}
	want := slCGRect{at.X, at.Y + 25, at.W, at.H - 25}
	if got := f.moved[4][40]; got != want || len(f.moved) != 1 {
		t.Fatalf("moved %v, want window 40 at %v (%s)", f.moved, want, f.lastLine)
	}
}

func TestSlVDBringFrontGivesUpWhenTheDisplayGoes(t *testing.T) {
	slVDAsked = sync.Once{}
	d := SlVirtualDisplayInfo{ID: 9, X: -393, Y: 0, Width: 393, Height: 852}
	f := &fakeFront{
		t:       time.Unix(0, 0),
		online:  func(at time.Duration) bool { return at < 10*time.Second },
		bounds:  func(time.Duration) slCGRect { return slCGRect{-393, 0, 393, 852} },
		trusted: func(time.Duration) bool { return false },
		wins:    []slVDWindow{{pid: 4, id: 40, bounds: slCGRect{0, 0, 800, 600}}},
	}
	slVDBringFrontWith(d, f.env())
	if f.moved != nil || f.t.Sub(f.start) > 12*time.Second {
		t.Fatalf("moved %v after %v", f.moved, f.t.Sub(f.start))
	}
	// Trusted from the start: no question, the window moves at once.
	f = &fakeFront{
		t:       time.Unix(0, 0),
		online:  func(time.Duration) bool { return true },
		bounds:  func(time.Duration) slCGRect { return slCGRect{-393, 0, 393, 852} },
		trusted: func(time.Duration) bool { return true },
		wins:    []slVDWindow{{pid: 4, id: 40, bounds: slCGRect{0, 0, 800, 600}}},
	}
	slVDAsked = sync.Once{}
	slVDBringFrontWith(d, f.env())
	if f.asked != 0 || f.moved[4][40] != (slCGRect{-393, 25, 393, 827}) || f.t.Sub(f.start) != 0 {
		t.Fatalf("asked %d, moved %v after %v", f.asked, f.moved, f.t.Sub(f.start))
	}
}
