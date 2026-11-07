package app

// e1_session.go: one DockSession record per thread, as lib/dockSession.ts
// keeps it. The browser half (c4_restore.go) reads and writes its
// browserTabs / activeBrowserTab inside the artifact dock's record
// (alma:artifact-dock-sessions) instead of a key of its own; what an
// earlier build kept under alma:c4-browser-sessions is folded in once and
// the old key dropped.

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// e1C4ReadSessions is c4ReadSessions over the dock's records.
func e1C4ReadSessions() map[string]c4Session {
	e1C4Migrate()
	out := map[string]c4Session{}
	for id, rec := range c1ArtReadSessions() {
		cs := c4Session{WorkspaceID: rec.WorkspaceID, ActiveBrowserTab: rec.ActiveBrowserTab, SavedAt: rec.SavedAt, BrowserTabs: []c4SessionTab{}}
		for _, t := range rec.BrowserTabs {
			cs.BrowserTabs = append(cs.BrowserTabs, c4SessionTab(t))
		}
		out[id] = cs
	}
	return out
}

// e1C4Save puts the workspace's tabs into the thread's dock record,
// keeping its tab and file (a new record takes what the dock shows).
func (a *App) e1C4Save(threadID, wsID string, tabs []c4SessionTab, active int) {
	e1C4Migrate()
	m := c1ArtReadSessions()
	rec, ok := m[threadID]
	if !ok || rec.WorkspaceID != wsID {
		rec = a.c1ArtSessionRecord(a.artS())
		rec.WorkspaceID = wsID
	}
	rec.BrowserTabs, rec.ActiveBrowserTab = e1C1Tabs(tabs), active
	a.c1Art().save(threadID, rec)
}

// e1C4Forget drops the thread's record (the dock closed there).
func (a *App) e1C4Forget(threadID string) {
	if _, ok := c1ArtReadSessions()[threadID]; ok {
		a.c1Art().remove(threadID)
	}
}

func e1C1Tabs(tabs []c4SessionTab) []c1ArtBrowserTab {
	out := make([]c1ArtBrowserTab, 0, len(tabs))
	for _, t := range tabs {
		out = append(out, c1ArtBrowserTab(t))
	}
	return out
}

// e1DockBrowserTabs is the record's browserTabs: the workspace's strip
// (snapshotBrowserTabs) when it has one, else the dock's single page.
func (a *App) e1DockBrowserTabs(s *artState) ([]c1ArtBrowserTab, int) {
	if w := a.bpS().ws[bpWsKey(s.wsID)]; w != nil {
		tabs, active := c4Snapshot(w)
		return e1C1Tabs(tabs), active
	}
	if s.brw.url != "" {
		return []c1ArtBrowserTab{{URL: s.brw.url}}, 0
	}
	return []c1ArtBrowserTab{}, -1
}

// e1C4Migrate folds alma:c4-browser-sessions into the dock's records: a
// thread with no record gets one (the dock was open there, so it opens
// again on the first visit), a record of the same workspace without tabs
// takes them; then the old key goes.
func e1C4Migrate() {
	old := map[string]c4Session{}
	if !artPrefGet(c4SessionsKey, &old) {
		return
	}
	m := c1ArtReadSessions()
	changed := false
	for id, o := range old {
		if len(o.BrowserTabs) == 0 {
			continue
		}
		rec, ok := m[id]
		switch {
		case !ok:
			rec = c1ArtDockSession{WorkspaceID: o.WorkspaceID, SavedAt: o.SavedAt}
		case rec.WorkspaceID != o.WorkspaceID || len(rec.BrowserTabs) > 1 || (len(rec.BrowserTabs) == 1 && len(o.BrowserTabs) == 1):
			continue
		}
		rec.BrowserTabs, rec.ActiveBrowserTab = e1C1Tabs(o.BrowserTabs), o.ActiveBrowserTab
		m[id] = rec
		changed = true
	}
	if changed {
		artPrefSet(c1ArtSessionsKey, c1ArtCapSessions(m, c1ArtMaxSessions))
	}
	e1PrefDel(c4SessionsKey)
}

// e1PrefDel removes key from the prefs file.
func e1PrefDel(key string) {
	artPrefsMu.Lock()
	prefs := artPrefsLoad()
	if _, ok := prefs[key]; !ok {
		artPrefsMu.Unlock()
		return
	}
	delete(prefs, key)
	all, _ := json.Marshal(artPrefsData)
	artPrefsMu.Unlock()
	p := artPrefsPath()
	if p == "" {
		return
	}
	go func() {
		artPrefsMu.Lock()
		defer artPrefsMu.Unlock()
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		_ = os.WriteFile(p, all, 0o644)
	}()
}
