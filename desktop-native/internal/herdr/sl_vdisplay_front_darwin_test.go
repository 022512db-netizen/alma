package herdr

import (
	"fmt"
	"sync"
	"testing"
	"time"
)

func TestSlVDFrontToMove(t *testing.T) {
	vd := slCGRect{-1170, 0, 1170, 2532}
	none := slCGRect{}
	main := func(id uint32, w, h float64) slVDWindow {
		return slVDWindow{pid: 9, id: id, bounds: slCGRect{100, 100, w, h}}
	}
	// Front to back: a small panel, then a real window.
	w, ok := slVDFrontToMove([]slVDWindow{main(1, 200, 80), main(2, 1200, 800), main(3, 900, 600)}, vd, none)
	if !ok || w.id != 2 {
		t.Fatalf("got %v %v, want window 2", w, ok)
	}
	// One filling the display already: nothing moves.
	fills := slVDWindow{pid: 4, id: 5, bounds: slCGRect{-1170, 25, 1170, 2507}}
	if _, ok := slVDFrontToMove([]slVDWindow{main(2, 1200, 800), fills}, vd, none); ok {
		t.Fatal("moved a window though one fills the display")
	}
	// A taller menu bar, a width the app rounds: it fills it all the same.
	fills.bounds = slCGRect{-1169, 33, 1168, 2499}
	if _, ok := slVDFrontToMove([]slVDWindow{fills}, vd, none); ok {
		t.Fatal("refitted a window that fills the display")
	}
	// One on it at the size it had on the display before (native.log
	// 2026-12-07 05:37:39, display 391): that one is fitted, not another.
	on := slVDWindow{pid: 4, id: 5, bounds: slCGRect{-1170, 25, 994, 1103}}
	if w, ok := slVDFrontToMove([]slVDWindow{main(2, 1200, 800), on}, vd, none); !ok || w.id != 5 {
		t.Fatalf("got %v %v, want window 5 fitted", w, ok)
	}
	// Only a real-size window counts as one on it: a sliver or a palette
	// there left the phone the wallpaper.
	sliver := slVDWindow{pid: 6, id: 60, bounds: slCGRect{-600, 1200, 1, 1}}
	palette := slVDWindow{pid: 6, id: 61, bounds: slCGRect{-800, 400, 260, 300}}
	if w, ok := slVDFrontToMove([]slVDWindow{sliver, palette, main(2, 1200, 800)}, vd, none); !ok || w.id != 2 {
		t.Fatalf("got %v %v, want window 2 though a sliver and a palette are on the display", w, ok)
	}
	// None on it: the one on the display before comes over, before the
	// Mac's frontmost.
	before := slCGRect{-994, -1762, 994, 1762}
	phone := slVDWindow{pid: 7, id: 70, bounds: slCGRect{-994, -1737, 994, 1737}}
	if w, ok := slVDFrontToMove([]slVDWindow{main(2, 1200, 800), phone}, vd, before); !ok || w.id != 70 {
		t.Fatalf("got %v %v, want window 70 from the display before", w, ok)
	}
	if _, ok := slVDFrontToMove(nil, vd, before); ok {
		t.Fatal("moved a window out of none")
	}
	if _, ok := slVDFrontToMove([]slVDWindow{sliver}, vd, none); ok {
		t.Fatal("moved a sliver")
	}
}

// A new shape's display takes over the windows of the one before: each of
// a real size fills it under its menu bar (it went over at its old size,
// the rest of the display wallpaper: native.log 2026-12-07 05:37:39-56);
// a panel keeps its size and place. Onto the Mac's own display (a going
// display's windows) nothing is made to fill it.
func TestSlVDMoveOverFrames(t *testing.T) {
	landscape := slCGRect{-1170, 0, 1170, 1128}
	portrait := slCGRect{-994, -1762, 994, 1762}
	chrome := slVDWindow{pid: 1, id: 10, bounds: slCGRect{-1170, 25, 1170, 1103}}
	panel := slVDWindow{pid: 1, id: 11, bounds: slCGRect{-1100, 100, 300, 200}}
	elsewhere := slVDWindow{pid: 2, id: 20, bounds: slCGRect{100, 100, 800, 600}}
	wins := []slVDWindow{chrome, panel, elsewhere}
	got := slVDMoveOverFrames(wins, landscape, portrait, true)
	if len(got) != 1 || len(got[1]) != 2 {
		t.Fatalf("moved %v, want pid 1's two windows", got)
	}
	if f := got[1][10]; f != (slCGRect{-994, -1737, 994, 1737}) {
		t.Fatalf("chrome at %v, want filling the portrait display", f)
	}
	if f := got[1][11]; f != (slCGRect{-994 + 70, -1762 + 25 + 100, 300, 200}) {
		t.Fatalf("panel at %v, want its size, same place", f)
	}
	// Back to landscape: fills that one too.
	got = slVDMoveOverFrames([]slVDWindow{{pid: 1, id: 10, bounds: got[1][10]}}, portrait, landscape, true)
	if f := got[1][10]; f != (slCGRect{-1170, 25, 1170, 1103}) {
		t.Fatalf("chrome back at %v, want filling the landscape display", f)
	}
	// Onto the Mac's own display: kept at its size.
	mac := slCGRect{0, 0, 1512, 982}
	got = slVDMoveOverFrames([]slVDWindow{chrome}, landscape, mac, false)
	if f := got[1][10]; f.W != 1170 || f.H != 957-25+25 && f.H != 957 {
		t.Fatalf("onto the Mac's display at %v, want its own size", f)
	}
}

func TestSlVDPlaceOnto(t *testing.T) {
	vd := slCGRect{-1740, 0, 1740, 1072}
	big := slVDWindow{pid: 9, id: 2, bounds: slCGRect{100, 100, 2400, 1400}}
	small := slVDWindow{pid: 9, id: 3, bounds: slCGRect{200, 200, 600, 400}}
	panel := slVDWindow{pid: 9, id: 6, bounds: slCGRect{200, 200, 300, 200}}
	on := slVDWindow{pid: 4, id: 5, bounds: slCGRect{-1500, 100, 600, 800}}
	wins := []slVDWindow{on, big, small, panel}
	// A window fills it under the menu bar, bigger or smaller.
	if w, f, ok := slVDPlaceOnto(wins, 2, vd); !ok || w.pid != 9 || f != (slCGRect{-1740, 25, 1740, 1047}) {
		t.Fatalf("big: %v %v %v", w, f, ok)
	}
	if _, f, ok := slVDPlaceOnto(wins, 3, vd); !ok || f != (slCGRect{-1740, 25, 1740, 1047}) {
		t.Fatalf("small: %v %v", f, ok)
	}
	// A panel: its own size, centred.
	if _, f, ok := slVDPlaceOnto(wins, 6, vd); !ok || f != (slCGRect{-1740 + 720, 25 + 423.5, 300, 200}) {
		t.Fatalf("panel: %v %v", f, ok)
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
	where    func(at time.Duration) (slCGRect, bool)
	trusted  func(at time.Duration) bool
	wins     []slVDWindow
	asked    int
	moved    map[int32]map[uint32]slCGRect
	moves    int
	onMove   func(pid int32, frames map[uint32]slCGRect)
	from     slCGRect
	keep     func() bool
	start    time.Time
	lastLine string
}

func (f *fakeFront) env() slVDFrontEnv {
	f.start = f.t
	at := func() time.Duration { return f.t.Sub(f.start) }
	var where func(uint32) (slCGRect, bool)
	if f.where != nil {
		where = func(uint32) (slCGRect, bool) { return f.where(at()) }
	}
	return slVDFrontEnv{
		online:  func(uint32) bool { return f.online(at()) },
		bounds:  func(uint32) slCGRect { return f.bounds(at()) },
		where:   where,
		trusted: func() bool { return f.trusted(at()) },
		ask:     func() { f.asked++ },
		from:    func() slCGRect { return f.from },
		keep:    f.keep,
		windows: func() []slVDWindow { return f.wins },
		move: func(pid int32, frames map[uint32]slCGRect) {
			if f.moved == nil {
				f.moved = map[int32]map[uint32]slCGRect{}
			}
			f.moved[pid] = frames
			f.moves++
			if f.onMove != nil {
				f.onMove(pid, frames)
				return
			}
			// The move takes: the window list shows it where it was set.
			for i, w := range f.wins {
				if r, ok := frames[w.id]; ok && w.pid == pid {
					f.wins[i].bounds = r
				}
			}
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
	// Trusted from the start: no question, the window moves at once (and
	// is looked at once more, a moment later).
	f = &fakeFront{
		t:       time.Unix(0, 0),
		online:  func(time.Duration) bool { return true },
		bounds:  func(time.Duration) slCGRect { return slCGRect{-393, 0, 393, 852} },
		trusted: func(time.Duration) bool { return true },
		wins:    []slVDWindow{{pid: 4, id: 40, bounds: slCGRect{0, 0, 800, 600}}},
	}
	slVDAsked = sync.Once{}
	slVDBringFrontWith(d, f.env())
	if f.asked != 0 || f.moved[4][40] != (slCGRect{-393, 25, 393, 827}) || f.moves != 1 || f.t.Sub(f.start) > time.Second {
		t.Fatalf("asked %d, moved %v after %v", f.asked, f.moved, f.t.Sub(f.start))
	}
}

// A move the app takes a moment over (the window list still shows the
// window where it was) is looked at again and set again; once the window
// fills the display, nothing more.
func TestSlVDBringFrontLooksAgainAfterTheMove(t *testing.T) {
	slVDAsked = sync.Once{}
	d := SlVirtualDisplayInfo{ID: 9, X: -994, Y: -1762, Width: 994, Height: 1762}
	to := slCGRect{d.X, d.Y, d.Width, d.Height}
	f := &fakeFront{
		t:       time.Unix(0, 0),
		online:  func(time.Duration) bool { return true },
		bounds:  func(time.Duration) slCGRect { return to },
		trusted: func(time.Duration) bool { return true },
		wins:    []slVDWindow{{pid: 4, id: 40, bounds: slCGRect{0, 0, 800, 600}}},
	}
	f.onMove = func(pid int32, frames map[uint32]slCGRect) {
		if f.moves == 2 { // the second set took
			f.wins = []slVDWindow{{pid: pid, id: 40, bounds: frames[40]}}
		}
	}
	slVDBringFrontWith(d, f.env())
	if f.moves != 2 || f.moved[4][40] != slVDFill(to) {
		t.Fatalf("%d moves, last %v, want 2 then filling (%s)", f.moves, f.moved, f.lastLine)
	}
}

// A display another has taken over from (the phone's shape changed again)
// moves nothing: its call would pull the window off the newer one.
func TestSlVDBringFrontLeavesADisplayNoLongerShowing(t *testing.T) {
	slVDAsked = sync.Once{}
	d := SlVirtualDisplayInfo{ID: 9, X: -393, Y: 0, Width: 393, Height: 852}
	f := &fakeFront{
		t:       time.Unix(0, 0),
		online:  func(time.Duration) bool { return true },
		bounds:  func(time.Duration) slCGRect { return slCGRect{-393, 0, 393, 852} },
		trusted: func(time.Duration) bool { return true },
		wins:    []slVDWindow{{pid: 4, id: 40, bounds: slCGRect{0, 0, 800, 600}}},
		keep:    func() bool { return false },
	}
	slVDBringFrontWith(d, f.env())
	if f.moves != 0 {
		t.Fatalf("moved %v onto a display no longer showing", f.moved)
	}
}

// yetone, 2026-12-22 20:36: turned from landscape to portrait, the phone
// saw white, a sliver of a window at its right edge. On a Mac with no
// screen of its own the old phone display was the main one, the new one
// was made beside it (the helper said 1170,0), and once the old one went
// macOS moved the new one to 0,0: the window went where the helper had
// said, off the display. The display's place now is read afresh.
func TestSlVDBringFrontGoesByWhereTheDisplayIsNow(t *testing.T) {
	slVDAsked = sync.Once{}
	d := SlVirtualDisplayInfo{ID: 107, X: 1170, Y: 0, Width: 1200, Height: 1892, Scale: 2}
	now := slCGRect{0, 0, 1200, 1892}
	f := &fakeFront{
		t:       time.Unix(0, 0),
		online:  func(time.Duration) bool { return true },
		bounds:  func(time.Duration) slCGRect { return slCGRect{1170, 0, 1200, 1892} }, // this process: stale
		where:   func(time.Duration) (slCGRect, bool) { return now, true },
		trusted: func(time.Duration) bool { return true },
		wins:    []slVDWindow{{pid: 4, id: 40, bounds: slCGRect{1170, 30, 1200, 1779}}}, // where it went before
	}
	slVDBringFrontWith(d, f.env())
	if got := f.moved[4][40]; got != slVDFill(now) {
		t.Fatalf("moved %v, want window 40 filling %v (%s)", f.moved, now, f.lastLine)
	}
	if f.t.Sub(f.start) > time.Second {
		t.Fatalf("took %v: no wait for this process to agree with the helper", f.t.Sub(f.start))
	}

	// The arrangement still changing when first read: the place it settles
	// on is the one used.
	slVDAsked = sync.Once{}
	f = &fakeFront{
		t:      time.Unix(0, 0),
		online: func(time.Duration) bool { return true },
		bounds: func(time.Duration) slCGRect { return slCGRect{1170, 0, 1200, 1892} },
		where: func(at time.Duration) (slCGRect, bool) {
			if at < 100*time.Millisecond {
				return slCGRect{1170, 0, 1200, 1892}, true
			}
			return now, true
		},
		trusted: func(time.Duration) bool { return true },
		wins:    []slVDWindow{{pid: 4, id: 40, bounds: slCGRect{0, 0, 800, 600}}},
	}
	slVDBringFrontWith(d, f.env())
	if got := f.moved[4][40]; got != slVDFill(now) || f.moves != 1 {
		t.Fatalf("%d moves, %v, want one filling %v (%s)", f.moves, f.moved, now, f.lastLine)
	}

	// A window filling the display where it is now stays.
	slVDAsked = sync.Once{}
	f = &fakeFront{
		t:       time.Unix(0, 0),
		online:  func(time.Duration) bool { return true },
		bounds:  func(time.Duration) slCGRect { return slCGRect{1170, 0, 1200, 1892} },
		where:   func(time.Duration) (slCGRect, bool) { return now, true },
		trusted: func(time.Duration) bool { return true },
		wins:    []slVDWindow{{pid: 4, id: 40, bounds: slVDFill(now)}},
	}
	slVDBringFrontWith(d, f.env())
	if f.moves != 0 {
		t.Fatalf("moved %v, the window filled the display already", f.moved)
	}
}

// The display moved while Alma waited for Accessibility: the window goes
// where it is once the grant comes.
func TestSlVDBringFrontLooksAgainAfterAccessibility(t *testing.T) {
	slVDAsked = sync.Once{}
	d := SlVirtualDisplayInfo{ID: 9, X: 1170, Y: 0, Width: 1200, Height: 1892}
	now := slCGRect{0, 0, 1200, 1892}
	f := &fakeFront{
		t:      time.Unix(0, 0),
		online: func(time.Duration) bool { return true },
		bounds: func(time.Duration) slCGRect { return now },
		where: func(at time.Duration) (slCGRect, bool) {
			if at < 5*time.Second {
				return slCGRect{1170, 0, 1200, 1892}, true
			}
			return now, true
		},
		trusted: func(at time.Duration) bool { return at >= 10*time.Second },
		wins:    []slVDWindow{{pid: 4, id: 40, bounds: slCGRect{0, 0, 800, 600}}},
	}
	slVDBringFrontWith(d, f.env())
	if got := f.moved[4][40]; got != slVDFill(now) {
		t.Fatalf("moved %v, want filling %v (%s)", f.moved, now, f.lastLine)
	}
}
