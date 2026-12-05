//go:build e2e

package app

// A very long agent session in the herdr chat: thousands of turns, each
// with thinking, tool calls with long results and a markdown reply, loaded
// at once and then growing live while the agent works, then read far up
// and back down. The chat must keep a frame's work and the memory it holds
// bounded by what is on screen, not by the length of the session (X,
// 2026-11-17: a chat of many turns crashed the app).

import (
	"bytes"
	"fmt"
	"image"
	"log"
	"math"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// hdcLongItems is n turns of a working session, from turn `from` on.
func hdcLongItems(from, n int) []any {
	long := strings.Repeat("a line of tool output that goes on for a while\n", 120)
	think := strings.Repeat("Considering the next step of the change carefully. ", 80)
	var items []any
	for i := from; i < from+n; i++ {
		at := time.Date(2026, 11, 2, 10, 0, 0, 0, time.UTC).Add(time.Duration(i) * time.Minute).Format(time.RFC3339)
		id := fmt.Sprint(i)
		items = append(items,
			map[string]any{"id": "u" + id, "kind": "user", "text": hdcLongTurn(i), "time": at},
			map[string]any{"id": "th" + id, "kind": "thinking", "text": think, "time": at},
			map[string]any{"id": "t" + id, "kind": "tool", "time": at, "tool": map[string]any{"id": "t" + id, "name": "Bash", "summary": "go test ./...",
				"input": map[string]any{"command": "go test ./..."}, "result": long, "done": true}},
			map[string]any{"id": "r" + id, "kind": "tool", "time": at, "tool": map[string]any{"id": "r" + id, "name": "Read", "summary": "src/file" + id + ".go",
				"input": map[string]any{"file_path": "/Users/me/src/file" + id + ".go"}, "result": long, "done": true}},
			map[string]any{"id": "a" + id, "kind": "assistant", "text": "Done with **turn " + id + "**.\n\n- one change\n- another change\n\n```go\nfunc f() int { return " + id + " }\n```", "time": at},
		)
	}
	return items
}

func hdcLongTurn(i int) string { return "Turn " + strconv.Itoa(i) + ": keep going with the next file." }

func hdcHeapMB() float64 {
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return float64(m.HeapAlloc) / (1 << 20)
}

// hdcPhases reads mygo's frame log (MYGO_FRAME_STATS=all): the app's own
// part of a frame, build, layout and paint, without the headless
// software rasterizer that draws the image.
type hdcPhases struct {
	mu  sync.Mutex
	app []float64
}

var hdcPhaseRe = regexp.MustCompile(`build ([0-9.]+)[^,]*, layout ([0-9.]+), paint ([0-9.]+)`)

func (h *hdcPhases) Write(b []byte) (int, error) {
	if m := hdcPhaseRe.FindSubmatch(b); m != nil {
		var sum float64
		for _, s := range m[1:] {
			v, _ := strconv.ParseFloat(string(s), 64)
			sum += v
		}
		h.mu.Lock()
		h.app = append(h.app, sum)
		h.mu.Unlock()
	}
	return len(b), nil
}

func (h *hdcPhases) take() []float64 {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := h.app
	h.app = nil
	return out
}

// hdcFrame is a measured stretch of frames: the mean wall time of one, and
// of the app's part when the frame log is on (else -1).
type hdcFrame struct {
	wall time.Duration
	app  float64
}

func (f hdcFrame) String() string {
	if f.app < 0 {
		return fmt.Sprintf("%.1f ms", f.wall.Seconds()*1000)
	}
	return fmt.Sprintf("%.1f ms (app %.1f ms)", f.wall.Seconds()*1000, f.app)
}

// hdcFrames runs n frames 16ms apart.
func hdcFrames(m *hdcMoE2E, ph *hdcPhases, n int) hdcFrame {
	ph.take()
	start := time.Now()
	for i := 0; i < n; i++ {
		m.drain()
		m.tt.Advance(16 * time.Millisecond)
		m.tt.Frame()
	}
	f := hdcFrame{wall: time.Since(start) / time.Duration(n), app: -1}
	if a := ph.take(); len(a) > 0 {
		f.app = 0
		for _, v := range a {
			f.app += v
		}
		f.app /= float64(len(a))
	}
	return f
}

// hdcBuiltTurns is how many of the session's turns the frame built.
func hdcBuiltTurns(m *hdcMoE2E) int {
	n := 0
	for _, s := range m.tt.Texts() {
		if strings.HasPrefix(s, "Turn ") {
			n++
		}
	}
	return n
}

func TestE2EHdcLongSession(t *testing.T) {
	const turns = 2000 // 10,000 items
	ph := &hdcPhases{}
	log.SetOutput(ph)
	t.Cleanup(func() { log.SetOutput(&bytes.Buffer{}) })

	m := hdcMoSetup(t)
	m.tt.SetScale(1) // the image is drawn in software: a quarter of the pixels
	base := hdcHeapMB()
	m.p.until(t, "the fixture", 20*time.Second, m.tt, func() bool { return len(m.state().Items) > 0 })
	load := func(from, to int) {
		go func() {
			for k := from; k < to; k += 100 {
				m.feed <- map[string]any{"type": "items", "items": hdcLongItems(k, min(100, to-k))}
			}
		}()
		for deadline := time.Now().Add(120 * time.Second); len(m.state().Items) < to*5; {
			if time.Now().After(deadline) {
				t.Fatalf("the session did not load: %d items, phase %+v", len(m.state().Items), m.state().Phase)
			}
			m.drain()
			m.tt.Frame()
			time.Sleep(5 * time.Millisecond)
		}
	}

	// A short session first: what a frame of this chat costs in this
	// harness, the image drawn in software included.
	load(0, 60)
	hdcFrames(m, ph, 5)
	short := hdcFrames(m, ph, 5)
	t.Logf("%d items: steady frame %v", len(m.state().Items), short)
	// With the frame log, the app's part of a frame; without it, the whole
	// frame, which drawing the image in software makes slow and uneven.
	bound := func(what string, f hdcFrame) {
		t.Helper()
		if f.app >= 0 && short.app >= 0 {
			if f.app > 50 || f.app > 2*short.app+5 {
				t.Errorf("%s: the app's part of a frame took %.1f ms, a short session's %.1f ms", what, f.app, short.app)
			}
		} else if f.wall > 2*short.wall+50*time.Millisecond {
			t.Errorf("%s: a frame took %v, a short session's %v: the frame grows with the session", what, f, short)
		}
	}

	// The rest of the session's history, a hundred turns at a time.
	load(60, turns)
	first := hdcFrames(m, ph, 3)
	steady := hdcFrames(m, ph, 5)
	built := hdcBuiltTurns(m)
	t.Logf("loaded %d items: first frames %v, steady frame %v, heap %.1f MB (base %.1f), turns built %d",
		len(m.state().Items), first, steady, hdcHeapMB(), base, built)
	bound("following the end", steady)

	// The agent keeps working: 200 more turns come in live, a few at a time.
	for k := 0; k < 40; k++ {
		m.feed <- map[string]any{"type": "items", "items": hdcLongItems(turns+k*5, 5)}
		want := (turns + k*5 + 5) * 5
		m.p.until(t, "live items", 20*time.Second, nil, func() bool { return len(m.state().Items) >= want })
		hdcFrames(m, ph, 2)
	}
	live := hdcFrames(m, ph, 5)
	built2 := hdcBuiltTurns(m)
	t.Logf("after live growth to %d items: steady frame %v, heap %.1f MB, turns built %d", len(m.state().Items), live, hdcHeapMB(), built2)
	bound("live", live)
	if !m.tt.HasText(hdcLongTurn(turns + 199)) {
		t.Fatalf("the latest turn is not shown; texts: %v", m.tt.Texts()[:min(20, len(m.tt.Texts()))])
	}
	// What is built is what the reader can scroll to near the end, not the
	// whole session.
	if built > hdcWinKeep/5+20 || built2 > hdcWinKeep/5+20 {
		t.Fatalf("built %d / %d turns of %d: the whole session is laid out every frame", built, built2, turns+200)
	}

	// The reader goes far up, a page at a time from the top of what is
	// built: what falls far below them is let go.
	ps := m.ps()
	for i := 0; i < 30; i++ {
		ps.scroll.Y = 0
		hdcFrames(m, ph, 4)
	}
	up := hdcFrames(m, ph, 5)
	builtUp := hdcBuiltTurns(m)
	t.Logf("scrolled up %d pages: steady frame %v, turns built %d, heap %.1f MB", 30, up, builtUp, hdcHeapMB())
	if ps.following || ps.winLast == "" {
		t.Fatalf("scrolled up: following %v, the window ends at %q", ps.following, ps.winLast)
	}
	if builtUp > 4*hdcWinPage/5+40 {
		t.Fatalf("scrolled up: %d turns built", builtUp)
	}
	bound("scrolled up", up)
	if m.tt.HasText(hdcLongTurn(turns + 199)) {
		t.Fatalf("scrolled up: the end of the session is still built")
	}

	// Reading down: the window comes back below the reader as they near its
	// end; what falls far above is let go once the view rests, and nothing
	// on screen moves as it goes.
	// Each step moves the view down by dy: a turn on screen must move up by
	// exactly that, whether or not the window let go above in that frame.
	ps.scroll.Y = 1000 // away from the top, where a page more comes in
	hdcFrames(m, ph, 3)
	const dy = 200 // Find's boxes are cut to the view: stay well inside it
	cuts := 0
	for i := 0; i < 400 && cuts < 2; i++ {
		seen, at := "", float32(0)
		for _, s := range m.tt.Texts() {
			if len(s) < 12 || len(m.tt.FindAll(s)) != 1 {
				continue
			}
			if r, ok := m.tt.Find(s); ok && r.Y > 150+dy && r.Y < 600 {
				seen, at = s, r.Y
				break
			}
		}
		if seen == "" {
			t.Fatalf("reading down: no turn on screen at %v of %v", ps.scroll.Y, ps.scroll.MaxY)
		}
		firstWas := ps.winFirst
		ps.scroll.Y += dy
		m.drain()
		m.tt.Advance(16 * time.Millisecond)
		m.tt.Frame()
		if ps.winFirst != firstWas {
			cuts++
		}
		r, ok := m.tt.Find(seen)
		if !ok || math.Abs(float64(r.Y-(at-dy))) > 1 {
			t.Fatalf("reading down, step %d: %q went from %v to %v (shown %v), not %v; window from %s, was %s; scroll %v of %v, anchor %v, held %d",
				i, seen, at, r.Y, ok, at-dy, ps.winFirst, firstWas, ps.scroll.Y, ps.scroll.MaxY, ps.anchor, ps.oldHold)
		}
	}
	if cuts == 0 {
		t.Fatalf("reading down: nothing above was let go")
	}
	if b := hdcBuiltTurns(m); b > 4*hdcWinPage/5+40 {
		t.Fatalf("reading down: %d turns built", b)
	}

	// Down to the end: the window comes back a page at a time, and the
	// chat follows the end again.
	for i := 0; i < 100 && (ps.winLast != "" || !ps.following); i++ {
		ps.scroll.Y = math.MaxFloat32
		hdcFrames(m, ph, 2)
	}
	hdcFrames(m, ph, 5)
	if ps.winLast != "" || !ps.following || !m.tt.HasText(hdcLongTurn(turns+199)) {
		t.Fatalf("back at the end: window ends at %q, following %v", ps.winLast, ps.following)
	}
	if b := hdcBuiltTurns(m); b > hdcWinKeep/5+20 {
		t.Fatalf("back at the end: %d turns built", b)
	}
	// What the window holds, and how far it scrolls: what far out of sight
	// is not built (hdc_cull.go) still takes its room.
	winFirst, maxY := ps.winFirst, ps.scroll.MaxY
	from, err := strconv.Atoi(strings.TrimLeft(winFirst, "uthr"))
	if err != nil {
		t.Fatalf("back at the end: the window starts at %q", winFirst)
	}
	full := turns + 200 - from // the window's turns

	// Shown anew, as when its tab is switched back to (a chat not built in
	// the frame before): the first frame builds the last few items, not the
	// whole window at once, and the rest comes in over the next frames
	// while the end stays in view (Discord: Sloan, a tab switch froze the
	// app 600ms laying out 427 texts).
	// A frame asks for the next while it fills in, and the Tester runs
	// those as one Frame: each is looked at as it is drawn.
	type shot struct {
		built int
		last  bool
	}
	var shots []shot
	m.tt.OnFrame(func(*image.RGBA) {
		shots = append(shots, shot{hdcBuiltTurns(m), m.tt.HasText(hdcLongTurn(turns + 199))})
	})
	ps.builtFrame = 0
	hdcFrames(m, ph, 1)
	m.tt.OnFrame(nil)
	peak := 0
	for _, s := range shots {
		peak = max(peak, s.built)
	}
	if len(shots) < 2 || shots[0].built > full/3 || peak < full-1 {
		t.Fatalf("shown anew: turns built frame by frame %v, the window's %d", shots, full)
	}
	for i, s := range shots {
		if !s.last {
			t.Fatalf("shown anew, frame %d: the latest turn is not shown (%v)", i, shots)
		}
	}
	hdcFrames(m, ph, 3)
	if ps.winFirst != winFirst || math.Abs(float64(ps.scroll.MaxY-maxY)) > 1 || ps.warm != 0 || !ps.following || !m.tt.HasText(hdcLongTurn(turns+199)) {
		t.Fatalf("shown anew, frames later: window from %s (was %s), scrolls %v (was %v), warm %d, following %v",
			ps.winFirst, winFirst, ps.scroll.MaxY, maxY, ps.warm, ps.following)
	}

	// Far up in one go, as a flung wheel or a dragged scroll bar does: every
	// frame shows rows, never boxes left empty, down to the window's oldest
	// turn.
	onScreen := func() string {
		for _, s := range m.tt.Texts() {
			if len(s) < 12 {
				continue
			}
			if r, ok := m.tt.Find(s); ok && r.Y > 100 && r.Y < 600 {
				return s
			}
		}
		return ""
	}
	for ps.scroll.Y > 0 {
		ps.scroll.Y = max(0, min(ps.scroll.Y, ps.scroll.MaxY)-2500)
		at := ps.scroll.Y
		m.drain()
		m.tt.Advance(16 * time.Millisecond)
		m.tt.Frame()
		if onScreen() == "" {
			t.Fatalf("jumped up to %v of %v: nothing on screen", at, ps.scroll.MaxY)
		}
		if at == 0 {
			break
		}
	}
	if r, ok := m.tt.Find(hdcLongTurn(from)); !ok || r.Y < 0 || r.Y > 720 {
		t.Fatalf("at the top: the window's oldest turn %q is not on screen (%v, %v)", hdcLongTurn(from), r, ok)
	}
}

func (m *hdcMoE2E) ps() *hdcPaneSt {
	s := m.a.hdcSt()
	for _, ps := range s.panes {
		return ps
	}
	return &hdcPaneSt{}
}
