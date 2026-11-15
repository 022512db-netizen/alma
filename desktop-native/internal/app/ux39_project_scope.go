package app

// ux39/ux40. T3Code scopes its thread list to a project: the thread menu has
// "Filter by <project>" (and "Show all projects" while it filters), and
// the list shows only that project's threads. Alma listed every thread of
// every project at once. Now:
//
//   - the thread menu has Filter by <project> for a thread in a project,
//     Show all projects while one is chosen;
//   - every list mode keeps to the project (a worktree's threads count as
//     its project's); the open thread always stays listed, so a new chat
//     does not vanish from under the cursor;
//   - the footer shows the project as a pill; a click shows all again;
//   - New Chat starts in the project while the list keeps to it;
//   - the choice is remembered across launches, and a project that is
//     gone filters nothing.

import (
	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

const ux39Key = "alma:project-scope"

var (
	ux39Scope  string
	ux39Loaded bool
)

// ux39Root is the project a workspace files under: a worktree's parent.
func (a *App) ux39Root(id string) string {
	if ws := a.sbWorkspace(id); ws != nil && ws.IsWorktree && ws.ParentWorkspaceID != nil && *ws.ParentWorkspaceID != "" {
		return *ws.ParentWorkspaceID
	}
	return id
}

// ux39Active is the project the list keeps to, "" for all.
func (a *App) ux39Active() string {
	if !ux39Loaded {
		ux39Loaded = true
		ux39Scope, _ = cvLocalGet(ux39Key)
	}
	if ux39Scope == "" || a.sbWorkspace(ux39Scope) == nil {
		return ""
	}
	return ux39Scope
}

// ux39Out reports whether the scope leaves t out of the list.
func (a *App) ux39Out(t *api.Thread, scope string) bool {
	if scope == "" || t.ID == a.current {
		return false
	}
	return t.WorkspaceID == nil || a.ux39Root(*t.WorkspaceID) != scope
}

// ux39Set scopes the list to a project, "" for all.
func (a *App) ux39Set(id string) {
	ux39Loaded = true
	ux39Scope = id
	cvLocalSet(ux39Key, id)
	a.sbTouch()
	if a.win != nil {
		a.win.Invalidate()
	}
}

// ux39MenuLabel is the thread menu's item for t: whether to show it, and
// its label.
func (a *App) ux39MenuLabel(t *api.Thread) (string, bool) {
	if t.WorkspaceID == nil || *t.WorkspaceID == "" {
		if a.ux39Active() != "" {
			return i18n.T("sidebar.contextMenu.showAllProjects", "Show all projects"), true
		}
		return "", false
	}
	root := a.ux39Root(*t.WorkspaceID)
	ws := a.sbWorkspace(root)
	if ws == nil {
		return "", false
	}
	if a.ux39Active() == root {
		return i18n.T("sidebar.contextMenu.showAllProjects", "Show all projects"), true
	}
	return i18n.T("sidebar.contextMenu.filterByProject", "Filter by {{name}}", "name", sbWsName(ws)), true
}

// ux39Toggle is the menu item's click for t.
func (a *App) ux39Toggle(t *api.Thread) {
	if t.WorkspaceID == nil || a.ux39Active() == a.ux39Root(*t.WorkspaceID) {
		a.ux39Set("")
		return
	}
	a.ux39Set(a.ux39Root(*t.WorkspaceID))
}

// ux39Pill is the footer's pill for the chosen project; a click shows all.
func (a *App) ux39Pill(c *ui.Context, p *theme.Palette) {
	scope := a.ux39Active()
	if scope == "" {
		return
	}
	name, _ := clipChars(sbWsName(a.sbWorkspace(scope)), 18)
	ui.Box(c).Width(4.875).Shrink(0)
	b := ui.ButtonBase(c.Key("ux39-pill")).Shrink(0).Gap(4.875).AlignItems(ui.Center).
		Label(i18n.T("sidebar.contextMenu.showAllProjects", "Show all projects"))
	a.sbmoPillLook(c, p, b, luFolderTree, name)
	if b.Clicked() {
		a.ux39Set("")
	}
}

// ux40NewLabel is the thread menu's "New thread on <branch>" (T3Code's
// new-thread-on-branch) for a thread in a worktree, "New thread in
// <project>" for one in a project: a new thread where t works.
func (a *App) ux40NewLabel(t *api.Thread) (string, bool) {
	if t.WorkspaceID == nil || *t.WorkspaceID == "" {
		return "", false
	}
	ws := a.sbWorkspace(*t.WorkspaceID)
	if ws == nil {
		return "", false
	}
	if ws.IsWorktree && ws.WorktreeBranch != nil && *ws.WorktreeBranch != "" {
		return i18n.T("sidebar.contextMenu.newThreadOnBranch", "New thread on {{branch}}", "branch", *ws.WorktreeBranch), true
	}
	return i18n.T("sidebar.contextMenu.newThreadInProject", "New thread in {{name}}", "name", sbWsName(ws)), true
}
