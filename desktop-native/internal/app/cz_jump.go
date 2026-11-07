package app

// VirtualizedMessageList's scrollToMessage: Virtuoso's scrollToIndex with
// behavior 'smooth', align 'start'. The virtualized ListState only jumps,
// so the glide runs on a ScrollState the list tracks while it is on its
// way (ui.ScrollState.ScrollTo), retargeted as the row's real place shows
// up, then the list is anchored at the row with ListState.ScrollTo. While
// it runs, the timeline shows the target as its current turn (Chat.tsx's
// setVisibleMessageId right after the scroll starts).

import (
	"math"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"
)

// czGlide is one smooth scroll of a thread's message list to a row.
type czGlide struct {
	ts       *threadState
	row      int
	sc       ui.ScrollState
	started  bool
	target   float32
	deadline time.Time
	// prevOff is the list's offset as the last frame laid it out, read
	// before this frame's list is built; rowAt is the row's top in the
	// list's content (that frame's coordinates), when it was built.
	prevOff float64
	rowAt   float32
	rowSeen bool
	pad     float32
}

var (
	czGlidesMu sync.Mutex
	czGlides   = map[*App]*czGlide{}
)

func (a *App) czGlideOf(ts *threadState) *czGlide {
	czGlidesMu.Lock()
	defer czGlidesMu.Unlock()
	if g := czGlides[a]; g != nil && g.ts == ts {
		return g
	}
	return nil
}

func (a *App) czGlideEnd() {
	czGlidesMu.Lock()
	delete(czGlides, a)
	czGlidesMu.Unlock()
}

// czScrollToRow smooth-scrolls ts's list so that row is at its top.
func (a *App) czScrollToRow(ts *threadState, row int) {
	czGlidesMu.Lock()
	czGlides[a] = &czGlide{ts: ts, row: row, deadline: time.Now().Add(2500 * time.Millisecond)}
	czGlidesMu.Unlock()
	a.update(func() {})
}

// czJumpRow is the row a glide of ts heads for, or -1; it reads the
// list's offset for czJumpSeen. chatList calls it before building the list.
func (a *App) czJumpRow(ts *threadState) int {
	g := a.czGlideOf(ts)
	if g == nil {
		return -1
	}
	g.prevOff, _, _ = ts.list.Metrics()
	g.rowSeen = false
	return g.row
}

// czJumpPinned is the row the timeline shows as current while a glide is
// on its way, or -1.
func (a *App) czJumpPinned(ts *threadState) int {
	if g := a.czGlideOf(ts); g != nil && g.started {
		return g.row
	}
	return -1
}

// czJumpSeen records where the glide's row was in the last frame: chatList
// calls it as it builds that row.
func (a *App) czJumpSeen(ts *threadState, list, row ui.Element) {
	g := a.czGlideOf(ts)
	if g == nil {
		return
	}
	rb, lb := row.Bounds(), list.Bounds()
	if rb.H <= 0 || lb.H <= 0 {
		return
	}
	g.rowAt = rb.Y - lb.Y - g.pad + float32(g.prevOff)
	g.rowSeen = true
}

// czJumpList runs the glide for ts's list, built this frame with top
// padding pad: it starts, retargets and ends it, and has the list track
// its ScrollState while it moves.
func (a *App) czJumpList(c *ui.Context, ts *threadState, list ui.Element, pad float32) {
	g := a.czGlideOf(ts)
	if g == nil {
		return
	}
	g.pad = pad
	n := 0
	if ts.data != nil {
		n = len(ts.data.Messages)
	}
	if g.row < 0 || g.row >= n || time.Now().After(g.deadline) {
		if g.row >= 0 && g.row < n {
			ts.list.ScrollTo(g.row, ui.Start)
		}
		a.czGlideEnd()
		return
	}
	_, content, view := ts.list.Metrics()
	maxY := float32(max(0, content-view))
	if g.started && g.sc.MaxY > 0 {
		maxY = g.sc.MaxY
	}
	want := g.rowAt
	if !g.rowSeen {
		// Not built yet: where the heights known so far put it.
		want = float32(content * float64(g.row) / float64(max(n, 1)))
	}
	want = max(0, min(want, maxY))
	switch {
	case !g.started:
		g.sc.X, g.sc.Y, g.sc.MaxY = 0, float32(g.prevOff), maxY
		g.started = true
		g.retarget(want)
	case g.sc.Scrolling():
		if g.rowSeen && czAbs(want-g.target) > 1 {
			g.retarget(want)
		}
	case czAbs(g.sc.Y-g.target) > 1:
		// The user scrolled: the glide stops there.
		a.czGlideEnd()
		return
	case g.rowSeen && czAbs(want-g.target) > 1:
		g.retarget(want)
	default:
		// There: anchor the list at the row, as ScrollTo leaves it.
		ts.list.ScrollTo(g.row, ui.Start)
		a.czGlideEnd()
		return
	}
	list.TrackScroll(&g.sc)
	c.After(16 * time.Millisecond)
}

// retarget heads the glide for y, as Chromium's programmatic smooth scroll
// does: ease-in-out, longer for longer distances.
func (g *czGlide) retarget(y float32) {
	d := float64(czAbs(y - g.sc.Y))
	dur := time.Duration(min(700, max(150, 12*math.Sqrt(d)))) * time.Millisecond
	g.target = y
	g.sc.ScrollTo(0, y, ui.Animation{Duration: dur, Ease: ui.EaseInOut})
}

func czAbs(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}
