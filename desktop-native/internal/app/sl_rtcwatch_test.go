package app

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/alma/desktop-native/internal/herdr"
)

// slWatchCap is a capture that can stop on its own, go quiet, and be asked
// for a picture.
type slWatchCap struct {
	o          herdr.SlCaptureOptions
	mu         sync.Mutex
	refreshes  int
	refreshErr error
	// answer: a refresh hands a picture (a live stream).
	answer  bool
	sample  time.Time
	stopped bool
}

func (c *slWatchCap) Size() (int, int) { return 2560, 1662 }
func (c *slWatchCap) Audio() bool      { return false }
func (c *slWatchCap) Stop()            { c.mu.Lock(); c.stopped = true; c.mu.Unlock() }
func (c *slWatchCap) Refresh() error {
	c.mu.Lock()
	c.refreshes++
	err, answer := c.refreshErr, c.answer
	c.mu.Unlock()
	if answer && err == nil {
		c.o.Video(slFakeFrame{})
	}
	return err
}
func (c *slWatchCap) LastSample() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.sample }
func (c *slWatchCap) state() (refreshes int, stopped bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.refreshes, c.stopped
}

type slWatchHarness struct {
	*slHarness
	cmu   sync.Mutex
	caps  []*slWatchCap
	fail  int // the next starts that fail
	clk   sync.Mutex
	clock time.Time
}

func newSlWatchHarness(manual bool) *slWatchHarness {
	w := &slWatchHarness{slHarness: newSlHarness(), clock: time.Unix(1_000_000, 0)}
	w.capFn = func(o herdr.SlCaptureOptions) (herdr.SlCapture, error) {
		w.cmu.Lock()
		defer w.cmu.Unlock()
		if w.fail > 0 {
			w.fail--
			return nil, errors.New("SCStream: the display is asleep")
		}
		c := &slWatchCap{o: o}
		w.caps = append(w.caps, c)
		return c, nil
	}
	if manual {
		w.b.manualWatch = true
		w.b.now = func() time.Time { w.clk.Lock(); defer w.clk.Unlock(); return w.clock }
	}
	return w
}

func (w *slWatchHarness) advance(d time.Duration) {
	w.clk.Lock()
	w.clock = w.clock.Add(d)
	w.clk.Unlock()
}

func (w *slWatchHarness) cap(i int) *slWatchCap {
	w.cmu.Lock()
	defer w.cmu.Unlock()
	if i >= len(w.caps) {
		return nil
	}
	return w.caps[i]
}

func (w *slWatchHarness) ncaps() int { w.cmu.Lock(); defer w.cmu.Unlock(); return len(w.caps) }

func (w *slWatchHarness) sess() *slBridgeSess {
	w.b.mu.Lock()
	defer w.b.mu.Unlock()
	return w.b.sess["s1"]
}

func (w *slWatchHarness) logs() string {
	var l []string
	for _, m := range w.sent() {
		if m["t"] == "log" {
			l = append(l, m["message"].(string))
		}
	}
	return strings.Join(l, "\n")
}

// start makes a connected display session.
func (w *slWatchHarness) start(t *testing.T) *slFakeRTC {
	t.Helper()
	w.in(slCreateMsg("s1", map[string]any{"kind": "display", "id": "screen:1:0"}, false))
	if w.ncaps() != 1 || len(w.rtcs) != 1 {
		t.Fatalf("%d captures, %d senders", w.ncaps(), len(w.rtcs))
	}
	r := w.rtcs[0]
	r.h.State("connected")
	return r
}

func slWaitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

func (r *slFakeRTC) nframes() int { r.mu.Lock(); defer r.mu.Unlock(); return len(r.natives) }

// TestSlWatchRestartsAStoppedCapture: ScreenCaptureKit ending the stream
// under a live connection used to leave the phone on the last picture for
// good ("display capture ended" logged, nothing else). The capture is
// started again at once, with the same options, into the same sender.
func TestSlWatchRestartsAStoppedCapture(t *testing.T) {
	w := newSlWatchHarness(false)
	r := w.start(t)
	c0 := w.cap(0)
	c0.o.Video(slFakeFrame{})
	if r.nframes() != 1 {
		t.Fatal("no first frame")
	}
	stoppedAt := time.Now()
	c0.o.Stopped(errors.New("The stream was stopped by the system"))
	slWaitFor(t, "a new capture", func() bool { return w.ncaps() == 2 })
	c1 := w.cap(1)
	if _, stopped := c0.state(); !stopped {
		t.Fatal("old capture not stopped")
	}
	if c1.o.DisplayID != 1 || c1.o.MaxW != c0.o.MaxW || c1.o.FPS != c0.o.FPS || c1.o.HideCursor != c0.o.HideCursor {
		t.Fatalf("restarted with %+v, was %+v", c1.o, c0.o)
	}
	slWaitFor(t, "the restart to land", func() bool { s := w.sess(); s.mu.Lock(); defer s.mu.Unlock(); return s.cap == c1 })
	c1.o.Video(slFakeFrame{})
	if r.nframes() != 2 {
		t.Fatal("the new capture's picture did not reach the sender")
	}
	t.Logf("picture back %v after the stream stopped (before: never)", time.Since(stoppedAt).Round(time.Microsecond))
	slWaitFor(t, "the restart's log", func() bool { return strings.Contains(w.logs(), "capture restarted in") })
	logs := w.logs()
	if !strings.Contains(logs, "watchdog: the capture ended (The stream was stopped by the system): restarting the capture (#1)") ||
		!strings.Contains(logs, "watchdog: capture restarted in") {
		t.Fatalf("logs:\n%s", logs)
	}
	t.Logf("bridge log:\n%s", logs)
	// The old capture saying so again, late, changes nothing.
	c0.o.Stopped(errors.New("again"))
	time.Sleep(20 * time.Millisecond)
	if w.ncaps() != 2 {
		t.Fatal("a stale stop restarted the capture again")
	}
	// The stats say so.
	r.h.Stats(herdr.Z4RTCLive{Width: 2560})
	var live map[string]any
	for _, m := range w.sent() {
		if m["t"] == "stats" {
			live = m["live"].(map[string]any)
		}
	}
	if live["captureRestarts"] != float64(1) {
		t.Fatalf("stats %v", live)
	}
	w.in(map[string]any{"t": "close", "id": "s1"})
	if _, stopped := c1.state(); !stopped {
		t.Fatal("close left the new capture running")
	}
}

// TestSlWatchQuietStreamIsAskedThenRestarted: a stream that hands nothing,
// not even an unchanged repeat, is asked for a picture; one that does not
// answer is started again.
func TestSlWatchQuietStreamIsAskedThenRestarted(t *testing.T) {
	w := newSlWatchHarness(true)
	w.start(t)
	s, c0 := w.sess(), w.cap(0)
	w.advance(slProbeAfter - time.Second)
	w.b.check(s)
	if n, _ := c0.state(); n != 0 {
		t.Fatal("asked too early")
	}
	w.advance(time.Second)
	w.b.check(s)
	slWaitFor(t, "a refresh", func() bool { n, _ := c0.state(); return n == 1 })
	w.advance(slProbeAnswer - 500*time.Millisecond)
	w.b.check(s)
	if w.ncaps() != 1 {
		t.Fatal("restarted before the stream had time to answer")
	}
	w.advance(500 * time.Millisecond)
	w.b.check(s)
	slWaitFor(t, "a restart", func() bool { return w.ncaps() == 2 })
	if !strings.Contains(w.logs(), "watchdog: no picture 2.5s after asking for one (6.5s since the last): restarting the capture (#1)") {
		t.Fatalf("logs:\n%s", w.logs())
	}
	t.Logf("bridge log:\n%s", w.logs())
}

// TestSlWatchStillScreenIsLeftAlone: a still screen whose stream keeps
// handing unchanged repeats is never asked; one whose stream answers an
// ask is asked less and less often, and never restarted.
func TestSlWatchStillScreenIsLeftAlone(t *testing.T) {
	w := newSlWatchHarness(true)
	w.start(t)
	s, c0 := w.sess(), w.cap(0)
	for range 40 {
		w.advance(slWatchTick)
		c0.mu.Lock()
		c0.sample = w.b.clock()
		c0.mu.Unlock()
		w.b.check(s)
	}
	if n, _ := c0.state(); n != 0 {
		t.Fatalf("a stream handing repeats was asked %d times", n)
	}
	// No repeats (macOS hands none when nothing moves), but it answers.
	c0.mu.Lock()
	c0.answer = true
	c0.mu.Unlock()
	start := w.b.clock()
	var asks []time.Duration
	for range 140 { // 70 s
		w.advance(slWatchTick)
		w.b.check(s)
		now := w.b.clock()
		s.mu.Lock()
		asked := s.w.askedAt.Equal(now)
		s.mu.Unlock()
		if asked {
			asks = append(asks, now.Sub(start))
			slWaitFor(t, "the answer", func() bool { s.mu.Lock(); defer s.mu.Unlock(); return s.w.frameAt.Equal(now) })
		}
	}
	if w.ncaps() != 1 {
		t.Fatal("a live still stream was restarted")
	}
	// 4 s, then 8, 16, 30 apart.
	want := []time.Duration{4 * time.Second, 12 * time.Second, 28 * time.Second, 58 * time.Second}
	if len(asks) != len(want) {
		t.Fatalf("asked at %v", asks)
	}
	for i := range want {
		if asks[i] != want[i] {
			t.Fatalf("asked at %v, want %v", asks, want)
		}
	}
	// A moving screen brings the next ask close again.
	s.video(slFakeFrame{})
	s.mu.Lock()
	pa := s.w.probeAfter
	s.mu.Unlock()
	if pa != slProbeAfter {
		t.Fatalf("probe after %v once the screen moved", pa)
	}
}

// TestSlWatchInputWithoutPicture: the phone clicked and nothing came back
// within slInputAnswer: the stream is asked right away, not at the next
// quiet probe.
func TestSlWatchInputWithoutPicture(t *testing.T) {
	w := newSlWatchHarness(true)
	r := w.start(t)
	s, c0 := w.sess(), w.cap(0)
	w.advance(time.Second)
	r.h.Input(`{"type":"tap","x":0.5,"y":0.5}`)
	w.advance(slInputAnswer - 100*time.Millisecond)
	w.b.check(s)
	if n, _ := c0.state(); n != 0 {
		t.Fatal("asked before the input had time to show")
	}
	w.advance(100 * time.Millisecond)
	w.b.check(s)
	slWaitFor(t, "a refresh", func() bool { n, _ := c0.state(); return n == 1 })
	// A picture after the input: nothing to ask.
	w2 := newSlWatchHarness(true)
	r2 := w2.start(t)
	s2, c2 := w2.sess(), w2.cap(0)
	r2.h.Input(`{"type":"tap"}`)
	w2.advance(100 * time.Millisecond)
	c2.o.Video(slFakeFrame{})
	w2.advance(2 * time.Second)
	w2.b.check(s2)
	if n, _ := c2.state(); n != 0 {
		t.Fatal("asked though the input brought a picture")
	}
}

// TestSlWatchOnlyWhileConnected: no peer, no watching (a session still
// negotiating, or one the phone dropped).
func TestSlWatchOnlyWhileConnected(t *testing.T) {
	w := newSlWatchHarness(true)
	w.in(slCreateMsg("s1", map[string]any{"kind": "display", "id": "screen:1:0"}, false))
	s, c0 := w.sess(), w.cap(0)
	w.advance(time.Minute)
	w.b.check(s)
	w.rtcs[0].h.State("disconnected")
	w.b.check(s)
	if n, _ := c0.state(); n != 0 || w.ncaps() != 1 {
		t.Fatal("watched a session with no peer")
	}
}

// TestSlWatchFailedRestartIsRetried: a restart that fails (the display
// asleep) is tried again, further apart each time, until one works.
func TestSlWatchFailedRestartIsRetried(t *testing.T) {
	w := newSlWatchHarness(true)
	w.start(t)
	s, c0 := w.sess(), w.cap(0)
	w.cmu.Lock()
	w.fail = 2
	w.cmu.Unlock()
	c0.o.Stopped(errors.New("display gone"))
	restarted := func() bool { s.mu.Lock(); defer s.mu.Unlock(); return !s.w.restarting }
	slWaitFor(t, "the first restart", restarted)
	if !strings.Contains(w.logs(), "restarting the capture failed: SCStream: the display is asleep; again in 1s") {
		t.Fatalf("logs:\n%s", w.logs())
	}
	w.advance(900 * time.Millisecond)
	w.b.check(s)
	if !restarted() || strings.Count(w.logs(), "restarting the capture (#") != 1 {
		t.Fatal("retried before its wait")
	}
	w.advance(100 * time.Millisecond)
	w.b.check(s)
	slWaitFor(t, "the second restart", func() bool { return restarted() && strings.Contains(w.logs(), "again in 2s") })
	w.advance(2 * time.Second)
	w.b.check(s)
	slWaitFor(t, "a capture", func() bool { return w.ncaps() == 2 && restarted() })
	if !strings.Contains(w.logs(), "restarting the capture (#3)") {
		t.Fatalf("logs:\n%s", w.logs())
	}
	s.mu.Lock()
	ok := s.cap == w.cap(1)
	s.mu.Unlock()
	if !ok {
		t.Fatal("the working capture is not the session's")
	}
}

// TestSlWatchCloseDuringRestart: a session closed while its capture is
// being started again leaves nothing running.
func TestSlWatchCloseDuringRestart(t *testing.T) {
	w := newSlWatchHarness(true)
	w.start(t)
	gate := make(chan struct{})
	inner := w.capFn
	w.capFn = func(o herdr.SlCaptureOptions) (herdr.SlCapture, error) {
		<-gate
		return inner(o)
	}
	w.cap(0).o.Stopped(errors.New("gone"))
	w.in(map[string]any{"t": "close", "id": "s1"})
	close(gate)
	slWaitFor(t, "the late capture", func() bool { return w.ncaps() == 2 })
	slWaitFor(t, "the late capture to stop", func() bool { _, st := w.cap(1).state(); return st })
}

// TestSlWatchGoneDisplayMovesToTheMain: a display taken away under a live
// connection (a virtual display gone, a monitor unplugged) was tried again
// and again, "display 208 / window 0 not found; again in 8s", and the
// phone sat on the last picture. The capture moves to the main display at
// once, keeps capturing it on later restarts, and the server hears of it.
func TestSlWatchGoneDisplayMovesToTheMain(t *testing.T) {
	w := newSlWatchHarness(true)
	w.b.mainDisplay = func() uint32 { return 7 }
	inner := w.capFn
	w.capFn = func(o herdr.SlCaptureOptions) (herdr.SlCapture, error) {
		if o.DisplayID == 1 && w.ncaps() > 0 {
			return nil, fmt.Errorf("ScreenCaptureKit: display 1 / window 0 not found: %w", herdr.ErrSlSourceGone)
		}
		return inner(o)
	}
	r := w.start(t)
	s := w.sess()
	w.cap(0).o.Stopped(errors.New("Failed to find any displays or windows to capture (-3815)"))
	slWaitFor(t, "the move", func() bool { return w.ncaps() == 2 })
	slWaitFor(t, "the restart", func() bool { s.mu.Lock(); defer s.mu.Unlock(); return !s.w.restarting && s.cap != nil })
	if got := w.cap(1).o.DisplayID; got != 7 {
		t.Fatalf("now capturing display %d", got)
	}
	var src map[string]any
	for _, m := range w.sent() {
		if m["t"] == "source" && m["lost"] != nil {
			src = m
		}
	}
	if src == nil || src["display"] != float64(7) || src["lost"] != float64(1) || src["width"] != float64(2560) {
		t.Fatalf("source %v; logs:\n%s", src, w.logs())
	}
	if !strings.Contains(w.logs(), "display 1 is gone: moving to display 7") || strings.Contains(w.logs(), "again in") {
		t.Fatalf("logs:\n%s", w.logs())
	}
	r.mu.Lock()
	l := append([]herdr.Z4RTCLimits(nil), r.limits...)
	r.mu.Unlock()
	if len(l) == 0 || l[len(l)-1].MaxW != 2560 {
		t.Fatalf("limits %+v", l)
	}
	// A later restart keeps to the display it moved to (after its
	// backoff: the last restart was just now).
	w.cap(1).o.Stopped(nil)
	slWaitFor(t, "the next restart to wait", func() bool { s.mu.Lock(); defer s.mu.Unlock(); return s.w.pending != "" })
	w.advance(time.Second)
	w.b.check(s)
	slWaitFor(t, "the next restart", func() bool { return w.ncaps() == 3 })
	if got := w.cap(2).o.DisplayID; got != 7 {
		t.Fatalf("restarted on display %d", got)
	}
}

func TestSlWatchRefreshUpdateAndIdleSampleAfterInput(t *testing.T) {
	w := newSlWatchHarness(true)
	r := w.start(t)
	s, c0 := w.sess(), w.cap(0)

	// update {refresh:true} triggers ForceKeyframe without touching capture limits.
	w.in(map[string]any{"t": "update", "id": "s1", "refresh": true})
	r.mu.Lock()
	kf := r.keyframes
	r.mu.Unlock()
	if kf != 1 {
		t.Fatalf("expected 1 ForceKeyframe, got %d", kf)
	}

	// Input followed only by idle samples (LastSample advances, frameAt does not)
	// still triggers a Refresh after slInputAnswer.
	w.advance(time.Second)
	r.h.Input(`{"type":"pointer","action":"click","x":0.5,"y":0.5}`)
	w.advance(slInputAnswer)
	c0.mu.Lock()
	c0.sample = w.b.clock()
	c0.mu.Unlock()
	w.b.check(s)
	slWaitFor(t, "refresh despite idle samples", func() bool { n, _ := c0.state(); return n == 1 })
}

func TestSlWatchProlongedCaptureLossFailsVideo(t *testing.T) {
	w := newSlWatchHarness(true)
	w.start(t)
	s, c0 := w.sess(), w.cap(0)
	w.cmu.Lock()
	w.fail = 10
	w.cmu.Unlock()
	c0.o.Stopped(errors.New("display asleep"))
	slWaitFor(t, "restart attempt", func() bool { s.mu.Lock(); defer s.mu.Unlock(); return !s.w.restarting && s.cap == nil })
	w.b.check(s) // records capLostAt
	w.advance(slCaptureLostFailAfter)
	w.b.check(s)
	var sawFailed bool
	for _, m := range w.sent() {
		if m["t"] == "state" && m["state"] == "failed" {
			sawFailed = true
		}
	}
	if !sawFailed {
		t.Fatalf("expected state=failed after prolonged capture loss; sent=%v", w.sent())
	}
}

// TestSlWatchRestartsBackOff: a capture whose refresh keeps failing (a
// loaded Mac's ScreenCaptureKit timing out updateConfiguration) was
// restarted every few seconds for as long as the phone stayed: each
// restart started fine, which reset the backoff. Restarts now come 1 s,
// 2 s, 4 s … apart up to slRestartBackoffMax, the stream isn't asked
// meanwhile, and a capture that went slRestartCalm without one starts
// over at once.
func TestSlWatchRestartsBackOff(t *testing.T) {
	w := newSlWatchHarness(true)
	inner := w.capFn
	failing := true
	w.capFn = func(o herdr.SlCaptureOptions) (herdr.SlCapture, error) {
		cp, err := inner(o)
		if c, ok := cp.(*slWatchCap); ok {
			if failing {
				c.refreshErr = errors.New("ScreenCaptureKit: updateConfiguration timed out")
			} else {
				c.answer = true
			}
		}
		return cp, err
	}
	w.start(t)
	s := w.sess()
	settled := func() bool {
		s.mu.Lock()
		defer s.mu.Unlock()
		return !s.w.restarting && (s.w.askedAt.IsZero() || s.w.pending != "" || !s.w.frameAt.Before(s.w.askedAt))
	}
	refreshes := func() int {
		n := 0
		for i := range w.ncaps() {
			r, _ := w.cap(i).state()
			n += r
		}
		return n
	}
	var at []time.Duration // when each restart happened
	var t0 time.Time
	run := func(d time.Duration) {
		for range int(d / slWatchTick) {
			w.advance(slWatchTick)
			n := w.ncaps()
			w.b.check(s)
			slWaitFor(t, "the watchdog to settle", settled)
			if w.ncaps() > n {
				at = append(at, w.b.clock().Sub(t0))
			}
		}
	}
	t0 = w.b.clock()
	run(10 * time.Minute)
	t.Logf("%d restarts in 10 min (before: one every %v, %d): at %v", len(at), slProbeAfter, int(10*time.Minute/slProbeAfter), at)
	if len(at) < 4 || len(at) > 14 {
		t.Fatalf("%d restarts in 10 min: %v", len(at), at)
	}
	for i := 1; i < len(at); i++ {
		gap := at[i] - at[i-1]
		want := min(time.Second<<(i-1), slRestartBackoffMax)
		if gap < want {
			t.Fatalf("restart %d came %v after the last, under its backoff %v: %v", i+1, gap, want, at)
		}
	}
	if !strings.Contains(w.logs(), "restarting the capture in ") {
		t.Fatalf("no deferred restart logged:\n%s", w.logs())
	}
	// Not asked while a restart waits: refreshes ≈ restarts, not ticks.
	if n := refreshes(); n > 2*len(at)+2 {
		t.Fatalf("%d refreshes for %d restarts", n, len(at))
	}
	// The capture comes good and stays so: after slRestartCalm the next
	// trouble restarts it at once.
	failing = false
	last := w.cap(w.ncaps() - 1)
	last.mu.Lock()
	last.refreshErr, last.answer = nil, true
	last.mu.Unlock()
	run(slRestartCalm + slRestartBackoffMax) // a pending restart may come first
	before := len(at)
	last = w.cap(w.ncaps() - 1)
	last.mu.Lock()
	last.refreshErr, last.answer = errors.New("ScreenCaptureKit: updateConfiguration timed out"), false
	last.mu.Unlock()
	deferred := strings.Count(w.logs(), "restarting the capture in ")
	run(slProbeMax + slWatchTick)
	if len(at) != before+1 || strings.Count(w.logs(), "restarting the capture in ") != deferred {
		t.Fatalf("after a calm spell: %d restarts, logs:\n%s", len(at)-before, w.logs())
	}
}

// TestSlWatchHiddenViewer: a still stream is not asked for pictures while
// nobody looks; it is again once the viewer is back.
func TestSlWatchHiddenViewer(t *testing.T) {
	w := newSlWatchHarness(true)
	w.start(t)
	s, c0 := w.sess(), w.cap(0)
	w.in(map[string]any{"t": "update", "id": "s1", "fps": 5})
	// Short of slHiddenPark, which stops the capture instead.
	for range int(slHiddenPark/slWatchTick) - 1 {
		w.advance(slWatchTick)
		w.b.check(s)
	}
	if n, _ := c0.state(); n != 0 {
		t.Fatalf("asked %d times while hidden", n)
	}
	w.in(map[string]any{"t": "update", "id": "s1", "fps": 30, "refresh": true})
	w.advance(slWatchTick)
	w.b.check(s)
	slWaitFor(t, "an ask", func() bool { n, _ := c0.state(); return n == 1 })
}

// TestSlWatchHiddenViewerParks: a viewer that doesn't look for
// slHiddenPark (an Android phone left in the background on the Screen
// page keeps its connection) had the Mac capture its screen at 1 fps for
// as long as it stayed, and macOS showed it as shared all the while
// (Discord: JoeyBase). The capture stops then, the watchdog leaves it
// stopped, and it starts again once the viewer looks.
func TestSlWatchHiddenViewerParks(t *testing.T) {
	w := newSlWatchHarness(true)
	r := w.start(t)
	s, c0 := w.sess(), w.cap(0)
	w.in(map[string]any{"t": "update", "id": "s1", "fps": 5})
	tick := func(d time.Duration) {
		for end := d; end > 0; end -= slWatchTick {
			w.advance(slWatchTick)
			w.b.check(s)
		}
	}
	tick(slHiddenPark - 2*slWatchTick)
	if _, stopped := c0.state(); stopped {
		t.Fatal("stopped before slHiddenPark")
	}
	tick(2 * slWatchTick)
	if _, stopped := c0.state(); !stopped {
		t.Fatalf("still capturing %s after the viewer stopped looking", slHiddenPark)
	}
	// Left alone: no restart, no failed video, however long.
	tick(slCaptureLostFailAfter * 6)
	c0.o.Stopped(errors.New("stopped"))
	tick(2 * slWatchTick)
	if w.ncaps() != 1 {
		t.Fatalf("%d captures while parked", w.ncaps())
	}
	for _, m := range w.sent() {
		if m["state"] == "failed" {
			t.Fatalf("sent %v while parked", m)
		}
	}
	if !strings.Contains(w.logs(), "the viewer has not looked for") {
		t.Fatalf("logs:\n%s", w.logs())
	}

	kf := func() int { r.mu.Lock(); defer r.mu.Unlock(); return r.keyframes }
	keys := kf()
	w.in(map[string]any{"t": "update", "id": "s1", "fps": 30})
	slWaitFor(t, "the capture back", func() bool { s.mu.Lock(); defer s.mu.Unlock(); return s.cap != nil && w.ncaps() == 2 })
	c1 := w.cap(1)
	if c1.o.FPS != 30 || c1.o.DisplayID != c0.o.DisplayID {
		t.Fatalf("started again with %+v", c1.o)
	}
	slWaitFor(t, "a key frame", func() bool { return kf() > keys })
	c1.o.Video(slFakeFrame{})
	if r.nframes() == 0 {
		t.Fatal("the new capture's picture did not reach the sender")
	}
	// Looking: it stays (a still screen answers when asked).
	c1.mu.Lock()
	c1.answer = true
	c1.mu.Unlock()
	tick(slHiddenPark * 2)
	if w.ncaps() != 2 {
		t.Fatalf("%d captures", w.ncaps())
	}
	if _, stopped := c1.state(); stopped {
		t.Fatal("parked while the viewer looks")
	}
	// Away again: parks again.
	w.in(map[string]any{"t": "update", "id": "s1", "fps": 5})
	tick(slHiddenPark + slWatchTick)
	if _, stopped := c1.state(); !stopped {
		t.Fatal("not parked the second time")
	}
	w.in(map[string]any{"t": "close", "id": "s1"})
}

// TestSlCloseWhileTheCaptureStarts: the server's socket dropping
// (closeAll) while a session's capture was still starting left that
// capture running with nobody to stop it, and macOS showed the screen as
// shared until Alma quit (Discord: JoeyBase).
func TestSlCloseWhileTheCaptureStarts(t *testing.T) {
	h := newSlHarness()
	started, release := make(chan struct{}), make(chan struct{})
	var c *slFakeCap
	h.capFn = func(o herdr.SlCaptureOptions) (herdr.SlCapture, error) {
		close(started)
		<-release
		c = &slFakeCap{o: o, w: 2560, h: 1662}
		return c, nil
	}
	done := make(chan struct{})
	go func() {
		h.in(slCreateMsg("s1", map[string]any{"kind": "display", "id": "screen:1:0"}, false))
		close(done)
	}()
	<-started
	h.b.closeAll()
	close(release)
	<-done
	if !c.stopped {
		t.Fatal("the capture started for a closed session runs on")
	}
	if len(h.rtcs) != 0 {
		t.Fatalf("%d senders made for a closed session", len(h.rtcs))
	}
}
