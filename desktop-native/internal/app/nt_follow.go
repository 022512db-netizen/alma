package app

import "github.com/yetone/alma/desktop-native/internal/herdr"

// A notification's click shows what it is about in the sidebar too, not
// only in the main area (Discord: Sloan): with the sidebar kept to one
// workspace, a chat or an agent from another one opened on the right
// while the left still listed the old workspace, its row nowhere in sight.

// ntFollowThread lets the chat list show thread id once it is open: a
// workspace (ux72) that leaves it out gives way to the one its project
// is in, else to every project, and the Projects tree scrolls to its row.
func (a *App) ntFollowThread(id string) {
	t := a.threadByID(id)
	if t == nil {
		return
	}
	if a.ux39Out(t, a.ux39ScopeKey()) {
		root := sbUncat
		if t.WorkspaceID != nil && *t.WorkspaceID != "" && a.sbWorkspace(*t.WorkspaceID) != nil {
			root = a.ux39Root(*t.WorkspaceID)
		}
		if sp := a.ux72SpaceOf(root); sp != "" {
			a.ux72Select(sp)
		} else {
			a.ux39SetAll(nil)
		}
	}
	a.sbReveal(id, false)
}

// ntFollowAgent moves the herdr side's workspace filter to the workspace
// of the agent path opens, when it keeps to another one.
func (a *App) ntFollowAgent(path string) {
	host, pane, ok := herdr.AgentsRoute(path)
	if !ok || a.hds.reg == nil {
		return
	}
	cur := a.hdsProject(host)
	if cur == "" {
		return
	}
	p := a.hds.reg.Store(host).State().Snapshot.FindPane(pane)
	if p == nil || p.WorkspaceID == "" || p.WorkspaceID == cur {
		return
	}
	a.hdsSetProject(host, p.WorkspaceID)
}
