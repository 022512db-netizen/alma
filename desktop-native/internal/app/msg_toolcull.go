package app

import (
	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// Discord (Sloan, 2026-11-20): a chat of ~2000 tool calls lagged once a
// turn's activity rail was open. The chat list builds only the messages
// in view, but a message is one row: an open rail of fifty tools built
// every tool's detail (diffs, output) on every frame, a hover included,
// ~50 ms a frame. A settled tool whose open row lay well outside the
// window last frame keeps its height and builds nothing, until it nears
// the window again.
//
// 0.4.929 (Sloan again): open rows were all it kept. With the timeline
// open, a turn of 155 Reads (closed rows) and their thinking built every
// row and every thought's Markdown on each frame the turn was in view:
// scrolling such a turn cost 8-17 ms a frame. Every settled row is kept
// now, closed or open, and so is a finished thought.

// Discord (tangcuyu, 2026-11-26): with two chats editing files at once,
// switching between them froze the window for seconds. A thread opened
// anew has no element from the last frame, so no bounds to cull by: the
// first frame built every row of the live turn's open rail, each Edit's
// diff shaped and laid out, 300 Edits ~4 s. A list at its end only grows
// below, so a settled row that lay well above the window when last seen
// lies further above it now: it keeps the height it was measured at,
// unbuilt, and the next frame, with bounds, builds whatever is near.

// msgCullMargin is how far outside the window, in DIPs, a row must be.
const msgCullMargin = 400

// msgCullRow is what a row's last layout left: the width its height h
// was measured at (0 until a build is read), and where its bottom lay,
// in a window winH tall. built marks a row built this frame: its size is
// read next frame. A row kept at its height is built again once the
// chat's width changes (a resize, the sidebar or the dock), so the
// height it keeps is never one for another width.
type msgCullRow struct {
	w, h, bottom, winW, winH float32
	built                    bool
}

// msgCullW is msgCullRow by row key.
var msgCullW = map[*App]map[string]*msgCullRow{}

// msgCullOff builds every row, for tests that compare against it.
var msgCullOff bool

// msgCullAtEnd notes, while the chat list builds a row, whether that
// list was at its end last frame (chatList), for rows with no element
// last frame. It returns what to restore.
func (a *App) msgCullAtEnd(atEnd bool) (restore func()) {
	s := a.msgState()
	prev := s.cullAtEnd
	s.cullAtEnd = atEnd
	return func() { s.cullAtEnd = prev }
}

// msgToolCulled sizes wrap as it was and reports true when pt's row
// (key) can go unbuilt this frame.
func (a *App) msgToolCulled(c *ui.Context, wrap ui.Element, key string, pt *api.Part) bool {
	// still changing: its height would go stale
	return a.msgRowCulled(c, wrap, key, pt.State == "output-available" || pt.State == "output-error")
}

// msgRowCulled sizes wrap as it was and reports true when the row (key)
// is settled and lay well outside the window last frame, so it can go
// unbuilt this frame. A key names one look of a row: a row that opens or
// closes takes another key and is built, and measured, again.
func (a *App) msgRowCulled(c *ui.Context, wrap ui.Element, key string, settled bool) bool {
	ws := msgCullW[a]
	if ws == nil || len(ws) > 20000 {
		ws = map[string]*msgCullRow{}
		msgCullW[a] = ws
	}
	winW, winH := c.Size()
	lb, r := wrap.LayoutBounds(), wrap.Bounds()
	e := ws[key]
	if e == nil {
		e = &msgCullRow{}
		ws[key] = e
	}
	fresh := r.H <= 0 || lb.H <= 0 // no element last frame: a thread opened anew
	if !fresh {
		if e.built {
			e.w, e.h, e.built = lb.W, lb.H, false // last frame built it: this is its size
		}
		e.bottom, e.winW, e.winH = r.Y+r.H, winW, winH
	}
	build := func() bool { e.built = true; return false }
	if !settled || msgCullOff {
		return build()
	}
	if a.find.open {
		return build() // find marks matches in the text it builds (ux12_find.go)
	}
	if e.built || e.w <= 0 {
		return build() // never measured, or built and not read since
	}
	if fresh {
		// The list is at its end and the window as it was: the row lies
		// as far above the end as before, or further.
		if !a.msgState().cullAtEnd || winW != e.winW || winH != e.winH || e.bottom >= -msgCullMargin {
			return build()
		}
		wrap.Height(e.h).Shrink(0)
		c.Invalidate() // the next frame has bounds to judge it by
		return true
	}
	if lb.W != e.w {
		return build()
	}
	if r.Y+r.H > -msgCullMargin && r.Y < winH+msgCullMargin {
		return build()
	}
	wrap.Height(lb.H).Shrink(0)
	return true
}
