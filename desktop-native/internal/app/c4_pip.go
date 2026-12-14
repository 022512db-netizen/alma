package app

// c4_pip.go: the browser mirror as preview-pip.ts keeps it.
//
//   - One item per workspace, id `browser:${workspace ?? 'sole'}` (here the
//     workspace key, "__none__" for the sole browser), whose source is
//     iabManager.resolve(workspace): the workspace's agent tab, else its
//     active tab, re-resolved on every frame so the mirror follows the
//     agent from tab to tab.
//   - Labelled with the agent's thread title, "Browser" without one.
//   - Expand brings the main window forward on that thread and opens the
//     dock's Browser once the thread's workspace is bound
//     (iab:reveal-browser).
//   - pipStack.attachToMainWindow: the panel moves with the main window.

import (
	"strings"
	"sync"
	"sync/atomic"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

type c4PipState struct {
	threads map[string]string // workspace key -> the thread the agent named
	reveal  string            // workspace key to open the Browser for once bound

	anchored  bool
	pipWin    atomic.Pointer[mygo.Window]
	aboveApps atomic.Bool
	mu        sync.Mutex
	last      mygo.Rectangle
	haveLast  bool
}

// c4PipKeyOf is the workspace key of w.
func (a *App) c4PipKeyOf(w *bpWs) string {
	for k, x := range a.bpS().ws {
		if x == w {
			return k
		}
	}
	return ""
}

// c4PipID is the mirror's item id for w (t when w is not in the map).
func (a *App) c4PipID(w *bpWs, t *bpTab) string {
	if k := a.c4PipKeyOf(w); k != "" {
		return "browser:" + k
	}
	return "browser:" + t.id
}

// c4PipTabID is c4PipID for a tab alone (br_iab_pip.go brIabPipManual).
func c4PipTabID(t *bpTab) string {
	bpStatesMu.Lock()
	defer bpStatesMu.Unlock()
	for _, s := range bpStates {
		for k, w := range s.ws {
			if w.find(t.id) == t {
				return "browser:" + k
			}
		}
	}
	return "browser:" + t.id
}

// c4PipBound is IabManager.resolve's tab: the agent's own, else the one
// the user has on screen.
func c4PipBound(w *bpWs) *bpTab {
	if w == nil {
		return nil
	}
	if t := w.find(w.agent); t != nil && !t.pinned && t.url != "" {
		return t
	}
	return w.activeTab()
}

// c4PipNoteThread records the thread an `alma iab navigate` named
// (br_iab.go brIabHandle; any goroutine).
func (a *App) c4PipNoteThread(ws, thread string) {
	if thread == "" {
		return
	}
	a.update(func() {
		key := ""
		if ws != "" {
			key = bpWsKey(ws)
		} else if t := a.threadByID(thread); t != nil {
			if id := artTargetWorkspace(t); id != "" {
				key = bpWsKey(id)
			}
		}
		if key == "" {
			return
		}
		ps := &a.c4S().pip
		if ps.threads == nil {
			ps.threads = map[string]string{}
		}
		ps.threads[key] = thread
	})
}

// c4PipThread is the thread a workspace's mirror belongs to: the one the
// agent named, else the dock's, else the latest thread on that workspace.
func (a *App) c4PipThread(key string) string {
	if id := a.c4S().pip.threads[key]; id != "" && a.threadByID(id) != nil {
		return id
	}
	if key == "" || key == bpNoWorkspace {
		return ""
	}
	if s := a.artS(); s.threadID != "" && bpWsKey(s.wsID) == key {
		if artIsHd(s.threadID) {
			// A herdr chat's dock: no Alma thread to go back to, nor
			// another one of that workspace's to be taken to instead.
			return ""
		}
		return s.threadID
	}
	best, at := "", ""
	for i := range a.threads {
		t := &a.threads[i]
		if bpWsKey(artTargetWorkspace(t)) == key && artTargetWorkspace(t) != "" && t.UpdatedAt >= at {
			best, at = t.ID, t.UpdatedAt
		}
	}
	return best
}

// c4PipLabel is `thread?.title?.trim() || 'Browser'`.
func (a *App) c4PipLabel(threadID string) string {
	if t := a.threadByID(threadID); t != nil {
		if a.persThread(threadID) {
			return persName()
		}
		if s := strings.TrimSpace(t.Title); s != "" {
			return s
		}
	}
	return "Browser"
}

// c4PipNewItem is the stack item for w's mirror.
func (a *App) c4PipNewItem(id string, w *bpWs, t *bpTab) bpPipItem {
	th := a.c4PipThread(a.c4PipKeyOf(w))
	if b := c4PipBound(w); b != nil {
		t = b
	}
	return bpPipItem{id: id, kind: "browser", label: a.c4PipLabel(th), ws: w, tab: t, threadID: th}
}

// c4PipFollow re-resolves the item's source tab and label (bpPipPoll).
func (a *App) c4PipFollow(it *bpPipItem) {
	if it.kind != "browser" || it.ws == nil {
		return
	}
	if t := c4PipBound(it.ws); t != nil && t.url != "" {
		it.tab = t
	}
	if th := a.c4PipThread(a.c4PipKeyOf(it.ws)); th != "" {
		it.threadID = th
	}
	it.label = a.c4PipLabel(it.threadID)
}

// c4PipExpand is focusMainWindow: the main window comes forward on the
// item's thread, and a browser mirror opens that thread's dock Browser.
func (a *App) c4PipExpand(it *bpPipItem) {
	if a.win != nil {
		go a.win.Focus()
	}
	if it == nil {
		return
	}
	// k1: origin navigates to the thread whether or not it still exists
	// (a deleted one opens its blank /chat/:id pane; here the 404 falls
	// back to the new chat), and asks for the reveal either way.
	if it.threadID != "" {
		a.navigate(it.threadID)
	}
	if it.kind == "browser" && it.ws != nil {
		a.c4S().pip.reveal = a.c4PipKeyOf(it.ws)
	}
}

// c4PipFrame runs once per main-window frame (c4Frame): the pending
// reveal, and the panel's anchoring to the main window.
func (a *App) c4PipFrame() {
	ps := &a.c4S().pip
	if ps.reveal != "" {
		s := a.artS()
		if own := a.artOwner(); own != "" && s.wsID != "" && s.threadID == own && bpWsKey(s.wsID) == ps.reveal {
			ps.reveal = ""
			a.artOpen(artTabPreview)
		}
	}
	a.bpPipLevelFrame() // bp_pip_level.go: a placement changed in Settings
	ps.pipWin.Store(a.bpS().pip.win)
	ps.aboveApps.Store(a.bpS().pip.aboveApps)
	if ps.anchored || a.win == nil {
		return
	}
	ps.anchored = true
	main := a.win
	go func() {
		b := main.Bounds()
		ps.mu.Lock()
		ps.last, ps.haveLast = b, true
		ps.mu.Unlock()
	}()
	main.OnMove(func() { go a.c4PipMainMoved(main) })
	main.OnFocus(func() { go a.c4PipMainFocused(main) })
}

// c4PipMainFocused re-syncs macOS child-window attachment when the main
// window returns to focus (e.g. after leaving full screen or returning
// from another Stage Manager group).
func (a *App) c4PipMainFocused(main *mygo.Window) {
	if main.IsDestroyed() {
		return
	}
	ps := &a.c4S().pip
	pw := ps.pipWin.Load()
	if pw == nil || pw.IsDestroyed() || ps.aboveApps.Load() {
		return
	}
	bpPipSyncMacAttach(pw, main, false)
}

// c4PipMainMoved shifts the panel by the main window's move.
func (a *App) c4PipMainMoved(main *mygo.Window) {
	if main.IsDestroyed() || !main.IsVisible() || main.IsMinimized() {
		return
	}
	nb := main.Bounds()
	ps := &a.c4S().pip
	ps.mu.Lock()
	defer ps.mu.Unlock()
	last, had := ps.last, ps.haveLast
	ps.last, ps.haveLast = nb, true
	dx, dy := nb.X-last.X, nb.Y-last.Y
	pw := ps.pipWin.Load()
	if !had || (dx == 0 && dy == 0) || pw == nil || pw.IsDestroyed() {
		return
	}
	// When attached as an AppKit child window on macOS, AppKit moves pw
	// synchronously with main; shifting it here too would double-move it.
	if bpPipMacAttached(pw, main) {
		return
	}
	c4PipShift(pw, dx, dy)
}

// c4PipShiftedBounds shifts pb by dx, dy and clamps it inside wa (when
// non-empty) so Stage Manager or display transitions never push the panel
// off-screen (Discord: cheng).
func c4PipShiftedBounds(pb mygo.Rectangle, dx, dy int, wa mygo.Rectangle) mygo.Rectangle {
	x, y := pb.X+dx, pb.Y+dy
	if wa.Width > 0 && wa.Height > 0 {
		maxX := wa.X + wa.Width - pb.Width
		if maxX < wa.X {
			maxX = wa.X
		}
		maxY := wa.Y + wa.Height - pb.Height
		if maxY < wa.Y {
			maxY = wa.Y
		}
		x = max(wa.X, min(x, maxX))
		y = max(wa.Y, min(y, maxY))
	}
	return mygo.Rectangle{X: x, Y: y, Width: pb.Width, Height: pb.Height}
}

// c4PipShift moves the panel by dx, dy (clamped to the work area) and
// remembers where it is.
func c4PipShift(pw *mygo.Window, dx, dy int) {
	pb := pw.Bounds()
	next := mygo.Rectangle{X: pb.X + dx, Y: pb.Y + dy, Width: pb.Width, Height: pb.Height}
	wa := mygo.Screen.DisplayMatching(next).WorkArea
	pw.SetBounds(c4PipShiftedBounds(pb, dx, dy, wa))
	bzPipSave(pw)
}

// c4Frame is c4's per-main-window-frame hook (bp_iab.go bpOverlays).
func (a *App) c4Frame(c *ui.Context) {
	a.c4RestoreFrame(c)
	a.c4PipFrame()
}
