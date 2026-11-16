package app

// PaneView's markSeen effect cleanup: a pane is read on leaving too, when
// another pane takes its place or no pane is built any more.

// hdcSeen notes the pane built this frame, marking the one before it read
// if it was another.
func (a *App) hdcSeen(sel *hdcSel) {
	g := a.hdg()
	if g.seenPane != "" && (g.seenHost != sel.HostID || g.seenPane != sel.Pane.ID) {
		a.hdsMarkSeen(g.seenHost, g.seenPane)
	}
	g.seenHost, g.seenPane, g.seenBuilt = sel.HostID, sel.Pane.ID, true
}

// hdSeenFrame ends a frame: a pane read before that was not built in it
// has been left, and is marked read once more.
func (a *App) hdSeenFrame() {
	g := a.hdg()
	if g.seenPane != "" && !g.seenBuilt {
		a.hdsMarkSeen(g.seenHost, g.seenPane)
		g.seenHost, g.seenPane = "", ""
	}
	g.seenBuilt = false
}

// hdsIsOpenPane reports whether the pane is the one shown, which is read
// as long as it is open.
func (a *App) hdsIsOpenPane(hostID, paneID string) bool {
	g := a.hdg()
	return g.seenHost == hostID && g.seenPane == paneID
}
