package app

// The dock folds away once the user closes what it was showing (Discord:
// WuSix): the last page of its browser, or a file opened from a chat.

// bpUserClose is a dock browser tab closed by the user (its X, a middle
// click, the tab menu). A strip left with only the fresh blank tab closes
// the dock while it shows the browser. Tabs an agent or a deleted
// environment closes go through bpClose and leave the dock as it is.
func (a *App) bpUserClose(w *bpWs, id string) {
	a.bpClose(w, id)
	if !bpOnlyBlank(w) {
		return
	}
	if s := a.artS(); s.open && s.tab == artTabPreview {
		a.artSetOpen(false)
	}
}

// bpOnlyBlank: the strip holds a single tab with no page.
func bpOnlyBlank(w *bpWs) bool { return len(w.tabs) == 1 && w.tabs[0].url == "" }

// artUserCloseFile is the preview's X. A file opened from a chat folds the
// explorer away for its preview, so with the explorer folded nothing is
// left to show and the dock closes; with the explorer out, the user is
// browsing the tree and the dock stays.
func (a *App) artUserCloseFile(s *artState) {
	a.artCloseFile(s)
	if s.explorerCollapsed && s.open && s.tab == artTabFiles {
		a.artSetOpen(false)
	}
}
