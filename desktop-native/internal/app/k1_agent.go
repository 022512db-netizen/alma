package app

// k1_agent.go: whether the user is "reading" when the agent needs a fresh
// tab (br_iab.go brIabNavigate), as ArtifactSidebar's onOpenTab decides it.
//
//   - A workspace that is not on screen gets openUrlForBackgroundAgent: the
//     agent's previous unpinned tab is replaced, and the new one comes to
//     the front of that workspace's strip (nobody is reading there).
//   - On screen, userReading is browserReadingRef (the dock open on its
//     Browser tab) && isUserOwnedTab(active): with the dock closed the agent's
//     tab comes to the front, it is not opened behind the user's page.

// k1AgentUserReading prepares w for the agent's new tab and reports
// openUrlForAgent's userReading.
func (a *App) k1AgentUserReading(key string, w *bpWs) bool {
	fg := key == bpNoWorkspace || key == a.c4FgKey()
	if !fg {
		if old := w.find(w.agent); old != nil && old.origin == "agent" && !old.pinned {
			a.bpClose(w, old.id)
		}
		return false
	}
	return a.brIabPanelVisible(key) && w.activeTab() != nil && bpUserOwned(w.activeTab())
}
