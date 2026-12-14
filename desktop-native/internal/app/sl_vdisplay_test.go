package app

import (
	"errors"
	"testing"
	"time"

	"github.com/yetone/alma/desktop-native/internal/herdr"
)

type fakeVDProc struct {
	id         uint32
	w, h       float64
	slot       int
	closed     bool
	failResize bool
}

// Resize: any other shape takes a new display.
func (p *fakeVDProc) Resize(w, h float64) (herdr.SlVirtualDisplayInfo, error) {
	if p.failResize {
		return herdr.SlVirtualDisplayInfo{}, errors.New("no")
	}
	if w != p.w || h != p.h {
		return herdr.SlVirtualDisplayInfo{}, herdr.ErrSlVDShape
	}
	p.w, p.h = w, h
	return herdr.SlVirtualDisplayInfo{ID: p.id, Width: w * 2, Height: h * 2, Scale: 2}, nil
}
func (p *fakeVDProc) Close() { p.closed = true }

type fakeVD struct {
	m        *slVDMgr
	procs    []*fakeVDProc
	gone     []uint32
	moved    [][2]uint32
	restored int
	pending  []func()
	failed   error
	fronted  []uint32
	from     []uint32
	onto     [][2]uint32
}

func newFakeVD() *fakeVD {
	f := &fakeVD{}
	f.m = &slVDMgr{
		spawn: func(w, h float64, slot int) (slVDProc, herdr.SlVirtualDisplayInfo, error) {
			if f.failed != nil {
				return nil, herdr.SlVirtualDisplayInfo{}, f.failed
			}
			p := &fakeVDProc{id: uint32(7 + len(f.procs)), w: w, h: h, slot: slot}
			f.procs = append(f.procs, p)
			return p, herdr.SlVirtualDisplayInfo{ID: p.id, X: 1512, Y: -1704, Width: w * 2, Height: h * 2, Scale: 2}, nil
		},
		gone:     func(id uint32) { f.gone = append(f.gone, id) },
		handOver: func(from, to uint32) { f.moved = append(f.moved, [2]uint32{from, to}) },
		snapshot: func() herdr.SlVDWindows { return nil },
		restore:  func(herdr.SlVDWindows) { f.restored++ },
		bringFront: func(info herdr.SlVirtualDisplayInfo, from uint32) {
			f.fronted = append(f.fronted, info.ID)
			f.from = append(f.from, from)
		},
		later:    func(fn func()) { f.pending = append(f.pending, fn) },
		moveOnto: func(info herdr.SlVirtualDisplayInfo, wid uint32) bool {
			f.onto = append(f.onto, [2]uint32{info.ID, wid})
			return true
		},
	}
	return f
}

// runLater runs what the manager put off (the old display's going).
func (f *fakeVD) runLater() {
	p := f.pending
	f.pending = nil
	for _, fn := range p {
		fn()
	}
}

func TestSlVDOnMakesTheDisplayOffTakesItAway(t *testing.T) {
	f := newFakeVD()
	r := f.m.request("s1", 393, 852)
	if r["error"] != nil || r["displayId"] != uint32(7) || r["width"] != 786.0 {
		t.Fatalf("on: %v", r)
	}
	if len(f.procs) != 1 || f.procs[0].slot != 0 {
		t.Fatalf("helpers: %d, want 1 in slot 0", len(f.procs))
	}
	// The same shape again: the same display.
	r = f.m.request("s1", 393, 852)
	if r["error"] != nil || r["displayId"] != uint32(7) || len(f.procs) != 1 {
		t.Fatalf("again: %v, helpers %d", r, len(f.procs))
	}
	r = f.m.request("s1", 0, 0)
	if r["removed"] != true || !f.procs[0].closed || len(f.gone) != 1 || f.gone[0] != 7 || f.restored != 1 {
		t.Fatalf("off: %v closed=%v gone=%v restored=%d", r, f.procs[0].closed, f.gone, f.restored)
	}
	if f.m.proc != nil {
		t.Fatal("still held after off")
	}
}

func TestSlVDNewShapeTakesANewDisplay(t *testing.T) {
	f := newFakeVD()
	f.m.request("s1", 393, 852)
	// The phone turned: a shape the display has no mode for. The new one,
	// in the other slot, answers at once; the old one stays until the
	// video moved.
	r := f.m.request("s1", 852, 393)
	if r["error"] != nil || r["displayId"] != uint32(8) || len(f.procs) != 2 || f.procs[1].slot != 1 {
		t.Fatalf("new shape: %v, helpers %d", r, len(f.procs))
	}
	if f.procs[0].closed {
		t.Fatal("the old display went before the video could move")
	}
	f.runLater()
	if !f.procs[0].closed || len(f.gone) != 1 || f.gone[0] != 7 {
		t.Fatalf("old: closed=%v gone=%v", f.procs[0].closed, f.gone)
	}
	if len(f.moved) != 1 || f.moved[0] != [2]uint32{7, 8} {
		t.Fatalf("windows moved %v, want 7→8", f.moved)
	}
	if f.restored != 0 {
		t.Fatal("windows put back while a display still shows")
	}
	// Turned back: slot 0 again.
	r = f.m.request("s1", 393, 852)
	if r["displayId"] != uint32(9) || f.procs[2].slot != 0 {
		t.Fatalf("again: %v", r)
	}
	f.m.closeAll()
	if !f.procs[1].closed || !f.procs[2].closed || f.restored != 1 {
		t.Fatalf("close: %v %v restored=%d", f.procs[1].closed, f.procs[2].closed, f.restored)
	}
}

func TestSlVDOffWhileTheOldDisplayIsGoing(t *testing.T) {
	f := newFakeVD()
	f.m.request("s1", 393, 852)
	f.m.request("s1", 852, 393)
	f.m.request("s1", 0, 0)
	if !f.procs[0].closed || !f.procs[1].closed || len(f.gone) != 2 || f.restored != 1 {
		t.Fatalf("off: closed %v %v gone=%v restored=%d", f.procs[0].closed, f.procs[1].closed, f.gone, f.restored)
	}
	if len(f.moved) != 0 {
		t.Fatalf("windows moved onto a display that is going: %v", f.moved)
	}
	f.runLater() // its timer: nothing left to do
	if len(f.gone) != 2 {
		t.Fatalf("gone twice: %v", f.gone)
	}
}

func TestSlVDNewShapeFailureKeepsTheOldDisplay(t *testing.T) {
	f := newFakeVD()
	f.m.request("s1", 393, 852)
	f.failed = errors.New("no room for another display")
	r := f.m.request("s1", 852, 393)
	if r["error"] != nil || r["displayId"] != uint32(7) || f.procs[0].closed {
		t.Fatalf("new shape failure: %v", r)
	}
}

func TestSlVDDisconnectTakesTheDisplayAway(t *testing.T) {
	f := newFakeVD()
	f.m.request("s1", 393, 852)
	f.m.closeAll()
	if !f.procs[0].closed || len(f.gone) != 1 {
		t.Fatalf("disconnect: closed=%v gone=%v", f.procs[0].closed, f.gone)
	}
	f.m.closeAll() // nothing left: no second removal
	if len(f.gone) != 1 {
		t.Fatalf("gone twice: %v", f.gone)
	}
}

func TestSlVDCreationFailureIsAnswered(t *testing.T) {
	f := newFakeVD()
	f.failed = errors.New("headless: this Mac has no display of its own")
	r := f.m.request("s1", 393, 852)
	if r["error"] != "headless: this Mac has no display of its own" || r["displayId"] != nil {
		t.Fatalf("failure: %v", r)
	}
	if f.m.proc != nil {
		t.Fatal("held after a failure")
	}
}

func TestSlVDAnotherSessionTakesItOver(t *testing.T) {
	f := newFakeVD()
	f.m.request("s1", 393, 852)
	// Same shape (e.g. phone reconnecting): reuses the already-settled helper.
	r := f.m.request("s2", 393, 852)
	if r["displayId"] != uint32(7) || len(f.procs) != 1 || f.procs[0].closed || f.m.owner != "s2" {
		t.Fatalf("same-shape takeover: reply=%v procs=%d closed=%v owner=%s", r, len(f.procs), f.procs[0].closed, f.m.owner)
	}
	// The first session's off no longer touches the second's display.
	f.m.request("s1", 0, 0)
	if f.procs[0].closed {
		t.Fatal("s1's off closed s2's display")
	}
	// Another session with a different shape smoothly hands over to slot 1.
	r = f.m.request("s3", 852, 393)
	if r["displayId"] != uint32(8) || len(f.procs) != 2 || f.m.owner != "s3" {
		t.Fatalf("different-shape takeover: reply=%v procs=%d owner=%s", r, len(f.procs), f.m.owner)
	}
	f.runLater()
	if !f.procs[0].closed || f.procs[1].closed {
		t.Fatalf("handover close: p0=%v p1=%v", f.procs[0].closed, f.procs[1].closed)
	}
}

func TestSlVDResizeFailureKeepsTheOldDisplay(t *testing.T) {
	f := newFakeVD()
	f.m.request("s1", 393, 852)
	f.procs[0].failResize = true
	r := f.m.request("s1", 393, 852)
	if r["error"] != nil || r["displayId"] != uint32(7) || r["width"] != 786.0 {
		t.Fatalf("resize failure: %v", r)
	}
}

func TestSlBridgeAnswersVDisplay(t *testing.T) {
	out := make(chan map[string]any, 4)
	b := newSlBridge(func(m map[string]any) { out <- m })
	f := newFakeVD()
	b.vd = f.m
	b.in([]byte(`{"t":"vdisplay","id":"s1","width":393,"height":852}`))
	if m := <-out; m["t"] != "vdisplay" || m["id"] != "s1" || m["displayId"] != uint32(7) {
		t.Fatalf("reply: %v", m)
	}
	b.in([]byte(`{"t":"vdwindow","id":"s1","window":42}`))
	if m := <-out; m["t"] != "vdwindow" || m["id"] != "s1" || m["window"] != uint32(42) || m["moved"] != true {
		t.Fatalf("vdwindow reply: %v", m)
	}
	b.in(nil) // the socket went
	b.vdDo(func() { out <- nil })
	<-out
	if !f.procs[0].closed {
		t.Fatal("the socket went, the display stayed")
	}
}

// Asks queued behind a slow one: only the newest is made and answered,
// with its seq (2026-12-11: a queue of stale shapes took minutes, each
// answer taken for the next ask's).
func TestSlBridgeSkipsSupersededVDisplay(t *testing.T) {
	out := make(chan map[string]any, 8)
	b := newSlBridge(func(m map[string]any) { out <- m })
	f := newFakeVD()
	b.vd = f.m
	gate := make(chan struct{})
	b.vdDo(func() { <-gate })
	b.in([]byte(`{"t":"vdisplay","id":"s1","width":382,"height":678,"seq":1}`))
	b.in([]byte(`{"t":"vdisplay","id":"s1","width":669,"height":951,"seq":2}`))
	b.in([]byte(`{"t":"vdisplay","id":"s2","width":400,"height":800,"seq":3}`))
	b.in([]byte(`{"t":"vdisplay","id":"s1","width":951,"height":669,"seq":4}`))
	close(gate)
	got := []map[string]any{<-out, <-out}
	b.vdDo(func() { out <- nil })
	if m := <-out; m != nil {
		t.Fatalf("a superseded ask was answered: %v", m)
	}
	if got[0]["id"] != "s2" || got[0]["seq"] != float64(3) {
		t.Fatalf("other id: %v", got[0])
	}
	if got[1]["id"] != "s1" || got[1]["seq"] != float64(4) || got[1]["width"] != float64(951*2) {
		t.Fatalf("newest: %v", got[1])
	}
	if len(f.procs) != 2 {
		t.Fatalf("%d displays made, want 2 (s2's, then s1's newest)", len(f.procs))
	}
}

// The read loop hands display asks over at once, never behind a capture.
func TestSlRtcFast(t *testing.T) {
	for raw, want := range map[string]bool{
		`{"t":"vdisplay","id":"a"}`: true,
		`{"t":"vdwindow","id":"a"}`: true,
		`{"t":"update","id":"a"}`:   false,
		`{"t":"create","id":"a"}`:   false,
		`nope`:                      false,
	} {
		if got := slRtcFast([]byte(raw)); got != want {
			t.Errorf("%s: %v", raw, got)
		}
	}
	if slRtcFast(nil) {
		t.Error("nil")
	}
}

// A helper that missed an answer's deadline is stale: its late line would
// be read as the next request's answer, so the next shape takes a new one.
func TestSlVDExecLateHelperIsReplaced(t *testing.T) {
	p := &slVDExec{lines: make(chan slVDLine, 4)}
	if _, err := p.read(10 * time.Millisecond); err == nil {
		t.Fatal("no answer, no error")
	}
	p.lines <- slVDLine{SlVirtualDisplayInfo: herdr.SlVirtualDisplayInfo{ID: 9}}
	if _, err := p.Resize(400, 800); !errors.Is(err, herdr.ErrSlVDShape) {
		t.Fatalf("a late helper resized: %v", err)
	}
	q := &slVDExec{lines: make(chan slVDLine, 1)}
	q.lines <- slVDLine{SlVirtualDisplayInfo: herdr.SlVirtualDisplayInfo{ID: 3}}
	if i, err := q.read(time.Second); err != nil || i.ID != 3 {
		t.Fatalf("%v %v", i, err)
	}
	close(q.lines)
	if _, err := q.read(time.Second); err == nil {
		t.Fatal("an ended helper answered")
	}
}

// A new display gets the frontmost window, so the phone sees more than
// the wallpaper (Discord: emmm); a new shape's display takes over the
// windows by handOver instead.
func TestSlVDNewDisplayGetsTheFrontWindow(t *testing.T) {
	f := newFakeVD()
	f.m.request("s1", 390, 844)
	if len(f.fronted) != 1 || f.fronted[0] != f.procs[0].id || f.from[0] != 0 {
		t.Fatalf("fronted %v from %v, want [%d] from none", f.fronted, f.from, f.procs[0].id)
	}
	f.m.request("s1", 390, 844) // the same shape again: no move
	if len(f.fronted) != 1 {
		t.Fatalf("fronted %v after the same shape, want one", f.fronted)
	}
	// A turn: a new display, which gets the window the phone was on (on
	// the old one) at once, filling it: the phone shows it as soon as it
	// is answered, and waiting for the hand-over showed it the wallpaper.
	f.m.request("s1", 844, 390)
	if len(f.fronted) != 2 || f.fronted[1] != f.procs[1].id || f.from[1] != f.procs[0].id {
		t.Fatalf("fronted %v from %v after the turn, want display %d from %d", f.fronted, f.from, f.procs[1].id, f.procs[0].id)
	}
	// Once the old one has handed over and gone, the new one is looked
	// at again (native.log 2026-12-07: a window handed over at its old
	// size, the rest wallpaper, was taken for "a window is on it").
	f.m.request("s1", 844, 390) // nothing new meanwhile
	f.runLater()
	if len(f.fronted) != 3 || f.fronted[2] != f.procs[1].id || f.from[2] != 0 {
		t.Fatalf("fronted %v from %v after the hand-over, want display %d again", f.fronted, f.from, f.procs[1].id)
	}
	if len(f.gone) != 1 || f.gone[0] != f.procs[0].id {
		t.Fatalf("gone %v", f.gone)
	}
}

// The phone going back and forth between two shapes (its tab page and its
// full screen, native.log 2026-12-07 05:37:26-38:01): each new display
// gets the window from the one before; a display that is itself about to
// be taken over from is not looked at again (its call would pull the
// window back off the new one).
func TestSlVDQuickShapesFillOnlyTheNewest(t *testing.T) {
	f := newFakeVD()
	f.m.request("s1", 585, 564)
	f.m.request("s1", 497, 881) // display 8, from 7; 7 still going
	f.m.request("s1", 585, 564) // display 9 before 7 went: 7 finished now, 8 taken over from
	want := []uint32{7, 8, 9}
	wantFrom := []uint32{0, 7, 8}
	if len(f.fronted) != 3 {
		t.Fatalf("fronted %v from %v, want %v from %v", f.fronted, f.from, want, wantFrom)
	}
	for i := range want {
		if f.fronted[i] != want[i] || f.from[i] != wantFrom[i] {
			t.Fatalf("fronted %v from %v, want %v from %v", f.fronted, f.from, want, wantFrom)
		}
	}
	if len(f.moved) != 1 || f.moved[0] != [2]uint32{7, 8} {
		t.Fatalf("handed over %v, want 7→8", f.moved)
	}
	f.runLater() // the first timer: its display finished already
	f.runLater()
	if len(f.fronted) != 4 || f.fronted[3] != 9 || f.from[3] != 0 {
		t.Fatalf("fronted %v from %v after 8 went, want 9 looked at again", f.fronted, f.from)
	}
	// What the real one checks before it moves anything: only the one
	// showing is the phone's.
	if f.m.showing(8) || !f.m.showing(9) {
		t.Fatalf("showing 8=%v 9=%v", f.m.showing(8), f.m.showing(9))
	}
	f.m.closeAll()
	if f.m.showing(9) {
		t.Fatal("showing after close")
	}
}

// A window the phone's dock chose goes onto the display of the phone that
// chose it, and only that phone's, only while it has one.
func TestSlVDWindowGoesOntoTheAskersDisplay(t *testing.T) {
	f := newFakeVD()
	if f.m.window("s1", 42) {
		t.Fatal("reported moved with no display")
	}
	if len(f.onto) != 0 {
		t.Fatalf("moved a window with no display: %v", f.onto)
	}
	f.m.request("s1", 393, 852)
	if f.m.window("s2", 42) {
		t.Fatal("reported moved for another session")
	}
	if len(f.onto) != 0 {
		t.Fatalf("another session moved a window onto s1's display: %v", f.onto)
	}
	if !f.m.window("s1", 42) {
		t.Fatal("expected moved=true for owning session")
	}
	if len(f.onto) != 1 || f.onto[0] != [2]uint32{7, 42} {
		t.Fatalf("onto: %v, want window 42 onto display 7", f.onto)
	}
	f.m.request("s1", 0, 0)
	if f.m.window("s1", 43) {
		t.Fatal("reported moved after display went")
	}
	if len(f.onto) != 1 {
		t.Fatalf("moved a window after the display went: %v", f.onto)
	}
}

// The Mac's own input is watched while a display stands, from its first
// coming to its going, across new shapes (Discord: xiaoyumuxi).
func TestSlVDWatchesTheMacWhileTheDisplayStands(t *testing.T) {
	f := newFakeVD()
	watched, stopped := 0, 0
	var get func() (herdr.SlVirtualDisplayInfo, herdr.SlVDWindows, bool)
	f.m.watch = func(g func() (herdr.SlVirtualDisplayInfo, herdr.SlVDWindows, bool)) func() {
		watched++
		get = g
		return func() { stopped++ }
	}
	f.m.request("s1", 393, 852)
	if watched != 1 || stopped != 0 {
		t.Fatalf("watched %d stopped %d", watched, stopped)
	}
	if info, _, ok := get(); !ok || info.ID != 7 {
		t.Fatalf("get = %+v %v", info, ok)
	}
	f.m.request("s1", 393, 852)
	f.m.request("s1", 852, 393) // a turn: a new display takes over
	f.runLater()
	if watched != 1 || stopped != 0 {
		t.Fatalf("after a new shape: watched %d stopped %d", watched, stopped)
	}
	if info, _, ok := get(); !ok || info.ID != 8 {
		t.Fatalf("get after a new shape = %+v %v", info, ok)
	}
	f.m.request("s1", 0, 0)
	if stopped != 1 {
		t.Fatalf("stopped %d", stopped)
	}
	if _, _, ok := get(); ok {
		t.Fatal("get answers a display after it went")
	}
	f.m.request("s1", 393, 852)
	f.m.closeAll()
	if watched != 2 || stopped != 2 {
		t.Fatalf("again: watched %d stopped %d", watched, stopped)
	}
}

// Discord: 思维怪怪 — wildcard teardown ("*", 0×0) drops any standing virtual
// display even if server ownership drifted or timed out.
func TestSlVDWildcardTeardownDropsStandingDisplay(t *testing.T) {
	f := newFakeVD()
	f.m.request("s1", 393, 852)
	if f.m.proc == nil {
		t.Fatal("expected display running")
	}
	r := f.m.request("*", 0, 0)
	if r["removed"] != true || f.m.proc != nil || !f.procs[0].closed || f.restored != 1 {
		t.Fatalf("wildcard teardown: reply=%v proc=%v closed=%v restored=%d", r, f.m.proc, f.procs[0].closed, f.restored)
	}
}
