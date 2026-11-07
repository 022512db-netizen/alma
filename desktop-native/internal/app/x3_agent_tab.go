package app

// x3OpenForAgent is origin's openUrlForAgent (src/atoms/browserTabs.ts):
// the agent never goes back to a tab it browsed before, so a tab never
// carries the previous environment over. The blank active tab takes the
// URL; else, with the user reading a page of their own in front, any blank
// tab or a new one takes it behind; else that tab comes to the front. The
// tab is set to the requested environment ("" is the default) every time.
func (a *App) x3OpenForAgent(w *bpWs, u string, userReading bool, envID string) *bpTab {
	if at := w.activeTab(); at != nil && at.url == "" {
		x3AgentTake(w, at, u, envID)
		return at
	}
	reading := userReading && w.activeTab() != nil && bpUserOwned(w.activeTab())
	var t *bpTab
	for _, x := range w.tabs {
		if x.url == "" {
			t = x
			break
		}
	}
	if t == nil {
		t = a.bpBlank(envID)
		w.tabs = append(w.tabs, t)
	}
	x3AgentTake(w, t, u, envID)
	if !reading {
		w.active = t.id
	}
	return t
}

func x3AgentTake(w *bpWs, t *bpTab, u, envID string) {
	t.url, t.origin, t.envID = u, "agent", envID
	w.agent = t.id
}
