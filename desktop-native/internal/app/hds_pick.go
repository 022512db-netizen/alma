package app

import (
	"github.com/yetone/alma/desktop-native/internal/herdr"
)

// hdsPickProject is a project chosen in the sidebar's filter. The filter
// moves to it and, unless the open conversation is one of its own, the
// right side follows (Discord: Taichi94, "选中项目后右侧还是别的项目的对话"):
// an agent waiting on you first, then one at work, then the one last open
// in that project, then its first. A project with none shows the empty
// page, never another project's chat. All keeps what is open.
func (a *App) hdsPickProject(sel hdsSel, id string) {
	if sel.Host == nil {
		return
	}
	host := sel.Host.ID
	a.hdsSetProject(host, id)
	route := a.cvRoute()
	_, _, screen := hdsRouteOf(route)
	if id == "" || sel.Store == nil || sel.Activity == nil || screen {
		return
	}
	_, _, isPane := herdr.AgentsRoute(route)
	_, _, isArch := herdr.ArchivePreviewRoute(route)
	if !isPane && !isArch && route != "/agents" {
		return
	}
	act := sel.Activity.State()
	list := a.hdsConversations(sel, &act, id)
	pane, keep := hdsPickIn(list, a.hds.shownPane, a.hds.lastIn[hdsLastKey(host, id)])
	switch {
	case keep:
	case pane != "":
		a.hdsOpenPane(host, pane)
	case route != "/agents":
		a.navigate("/agents")
	}
}

// hdsPickIn is the conversation of a project to show: keep is true when
// the shown one is already in it; else the pane to open, "" for none.
func hdsPickIn(list []herdr.Conversation, shown, last string) (pane string, keep bool) {
	for _, cv := range list {
		if shown != "" && cv.Pane.ID == shown {
			return "", true
		}
	}
	for _, want := range []herdr.AgentStatus{herdr.StatusBlocked, herdr.StatusWorking} {
		for _, cv := range list {
			if cv.Pane.Agent != "" && cv.Pane.AgentStatus == want {
				return cv.Pane.ID, false
			}
		}
	}
	for _, cv := range list {
		if last != "" && cv.Pane.ID == last {
			return last, false
		}
	}
	if us := hdsUnits(list); len(us) > 0 {
		return us[0].Lead.Pane.ID, false
	}
	return "", false
}

func hdsLastKey(host, space string) string { return host + "\x00" + space }

// hdsNoteShown keeps the pane shown as the one last open in its project,
// for hdsPickProject.
func (a *App) hdsNoteShown(host string, snap herdr.Snapshot, p *herdr.Pane) {
	if host == "" || p == nil || p.WorkspaceID == "" {
		return
	}
	space := p.WorkspaceID
	if sp := snap.SpaceOf(space); sp != nil {
		space = sp.ID
	}
	k := hdsLastKey(host, space)
	if a.hds.lastIn[k] == p.ID {
		return
	}
	if a.hds.lastIn == nil {
		a.hds.lastIn = map[string]string{}
	}
	a.hds.lastIn[k] = p.ID
}
