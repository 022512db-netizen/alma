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

// msgCullMargin is how far outside the window, in DIPs, a row must be.
const msgCullMargin = 400

// msgCullW is, by row key, the width a row's height was measured at: a
// row kept at its height is built again once the chat's width changes
// (a resize, the sidebar or the dock), so the height it keeps is never
// one for another width. 0 means "built this frame: read it next frame".
var msgCullW = map[*App]map[string]float32{}

// msgToolCulled sizes wrap as it was and reports true when pt's open row
// (key) can go unbuilt this frame.
func (a *App) msgToolCulled(c *ui.Context, wrap ui.Element, key string, pt *api.Part) bool {
	ws := msgCullW[a]
	if ws == nil || len(ws) > 20000 {
		ws = map[string]float32{}
		msgCullW[a] = ws
	}
	lb := wrap.LayoutBounds()
	w, seen := ws[key]
	if seen && w == 0 {
		w = lb.W // last frame built it: this is its width
		ws[key] = w
	}
	build := func() bool { ws[key] = 0; return false }
	if pt.State != "output-available" && pt.State != "output-error" {
		return build() // still changing: its height would go stale
	}
	if a.find.open {
		return build() // find marks matches in the text it builds (ux12_find.go)
	}
	r := wrap.Bounds()
	if r.H <= 0 || lb.H <= 0 || !seen || lb.W != w {
		return build()
	}
	_, winH := c.Size()
	if r.Y+r.H > -msgCullMargin && r.Y < winH+msgCullMargin {
		return build()
	}
	wrap.Height(lb.H).Shrink(0)
	return true
}
