package app

import (
	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/i18n"
)

// Show in Project (Discord: Lifesign — with many projects open, a chat found
// by search or in Chats/GTD could not be placed in the Projects tree): the
// sidebar goes to Projects, the chat's project opens (its fold too, when
// the chat sits past the recent few), the list scrolls to the row, and the
// chat is opened so the row carries the selection. A thread opened from
// the palette while in Projects is revealed the same way, without the mode
// change.

func init() {
	palHooks["action:show-in-project"] = func(a *App) { a.sbReveal(a.current, true) }
	paletteActions = append(paletteActions,
		paletteActionItem{id: "action:show-in-project", labelKey: "sidebar.contextMenu.showInProject", label: "Show in Project",
			keywords: []string{"reveal", "locate", "find in sidebar", "project tree", "show in sidebar", "定位", "所属项目"}, icon: luTarget, needsThread: true})
}

// sbShowInProjectLabel is the thread menu's item.
func sbShowInProjectLabel() string {
	return i18n.T("sidebar.contextMenu.showInProject", "Show in Project")
}

// sbReveal shows id in the Projects tree; toProjects switches the sidebar
// there first (it does nothing in another mode otherwise).
func (a *App) sbReveal(id string, toProjects bool) {
	t := a.threadByID(id)
	if t == nil || ux38Archived(t) {
		return
	}
	if a.sidebarMode != "project" {
		if !toProjects {
			return
		}
		a.setSidebarMode("project")
	}
	a.sidebarShown = true
	if a.current != id {
		a.navigate(id)
	}
	a.sb.revealID = id
	a.sb.proj.rev++
}

// sbRevealPrep runs in sbProjBuild once the groups are known and before
// the items are flattened: it opens what hides the thread. It reports
// whether the thread was found.
func (a *App) sbRevealPrep(groups []sbProjGroup, idleFrom int) bool {
	s := &a.sb
	id := s.revealID
	for gi := range groups {
		g := &groups[gi]
		for k, ti := range g.threads {
			if a.sbThread(ti).ID != id {
				continue
			}
			if s.projCollapsed[g.id] {
				delete(s.projCollapsed, g.id)
				a.sbSaveCollapsed()
			}
			if s.mo.closeID == g.id {
				s.mo.closeID = ""
			}
			if k >= a.sbRecentN() {
				if s.projRevealed == nil {
					s.projRevealed = map[string]bool{}
				}
				s.projRevealed[g.id] = true
			}
			if gi >= idleFrom {
				s.projIdleShown = true
			}
			return true
		}
	}
	return false
}

// sbRevealScroll runs after the items are flattened: the list scrolls to
// the row, centred.
func (a *App) sbRevealScroll() {
	s := &a.sb
	id := s.revealID
	s.revealID = ""
	for i := range s.projItems {
		it := &s.projItems[i]
		if it.kind == sbPKRow && a.sbThread(it.ti).ID == id {
			s.projList.ScrollTo(i+s.projLead, ui.Center)
			return
		}
	}
}
