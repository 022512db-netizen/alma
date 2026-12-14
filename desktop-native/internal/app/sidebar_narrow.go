package app

import "github.com/egoist/mygo/ui"

// In a window too narrow for its columns (the sidebar, the chat and the
// open dock, or the sidebar and the chat alone), the sidebar steps aside
// instead of squeezing the chat below its minimum: the conversation and the
// panel keep usable widths. That lets the window's minimum width be 500,
// so it can take a third of the screen in macOS Split View (Discord: xsw).

// sbNarrowState remembers whether the window was too narrow last frame and
// whether it was this, not the user, that hid the sidebar.
type sbNarrowState struct {
	cramped    bool
	autoHidden bool
}

// sbCramped is whether, with the sidebar shown, the chat column between it
// and the window's edge, or the open dock at its minimum width, would be
// narrower than artMinChatColumn.
func (a *App) sbCramped(winW float32) bool {
	if winW <= 0 || a.bpFocusActive() {
		return false
	}
	w := a.sbLaidW()
	side := w3Num(w+10, w)
	room := winW - side - a.artPanelW() - a.leadPanelW()
	if s := a.artS(); s.open && a.artOwner() != "" {
		room -= artMinWidth
	}
	return room < artMinChatColumn
}

// sbNarrowCollapse hides the sidebar when the window becomes cramped (the
// dock opens, or the window narrows) and shows it again once there is room,
// if it was hidden for that reason. It acts on the change only, so a sidebar
// the user opens in a narrow window stays open, and one the user closed
// stays closed.
func (a *App) sbNarrowCollapse(c *ui.Context) {
	winW, _ := c.Size()
	n := &a.sbNarrow
	if a.sidebarShown {
		n.autoHidden = false // shown again, by the user or below
	}
	cr := a.sbCramped(winW)
	if cr == n.cramped {
		return
	}
	n.cramped = cr
	switch {
	case cr && a.sidebarShown:
		a.sidebarShown = false
		n.autoHidden = true
	case !cr && n.autoHidden:
		a.sidebarShown = true
		n.autoHidden = false
	}
}
