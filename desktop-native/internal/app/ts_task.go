package app

// The Task card's pinned header (task-tool.tsx handleOpenChange): closing
// the card from its header while the header is pinned to the top of the
// chat would shrink a row whose top is far above the view, and the list,
// which keeps that row's top where it was, would drop the header out of
// sight. As Electron does, first bring the card's own top to where the
// pinned header is drawn (nothing moves on screen), then close instantly.

import (
	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// tsTaskCollapsePinned runs on a click that closes the card key: when its
// header h is pinned below the card's top, it scrolls the chat list up by
// that much and makes the close instant.
func (a *App) tsTaskCollapsePinned(m *api.Message, key string, card, h ui.Element) {
	if m == nil {
		return
	}
	ts := a.states[m.ThreadID]
	if ts == nil {
		return
	}
	off := h.LayoutBounds().Y - card.LayoutBounds().Y
	if off <= 1 {
		return
	}
	ts.list.ScrollBy(-float64(off))
	if a.tk.tsSnap == nil {
		a.tk.tsSnap = map[string]bool{}
	}
	a.tk.tsSnap[key] = true
}

// tsTaskSnap reports, once, whether the card key closes instantly.
func (a *App) tsTaskSnap(key string) bool {
	if !a.tk.tsSnap[key] {
		return false
	}
	delete(a.tk.tsSnap, key)
	return true
}
