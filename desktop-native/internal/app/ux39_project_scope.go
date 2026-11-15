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
	"errors"
	"strings"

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

// ---- ux41: Turn into project ----
//
// T3Code turns a thread started from scratch into a project. In Alma a
// chat that worked without a project ran in a hidden temporary folder,
// and what it built there stayed out of reach of the Projects list. The
// thread menu's Turn into project keeps that folder as a project, named
// after the thread.

var luFolderPlus = lucide(`<path d="M12 10v6"></path><path d="M9 13h6"></path><path d="M20 20a2 2 0 0 0 2-2V8a2 2 0 0 0-2-2h-7.9a2 2 0 0 1-1.69-.9L9.6 3.9A2 2 0 0 0 7.93 3H4a2 2 0 0 0-2 2v13a2 2 0 0 0 2 2Z"></path>`)

var ux41Busy = map[string]bool{}

// ux41Offer reports whether t works in a temporary folder: the sidebar
// lists every project but the hidden temporary ones.
func (a *App) ux41Offer(t *api.Thread) bool {
	if t.WorkspaceID == nil || *t.WorkspaceID == "" || a.sb.workspaces == nil || ux41Busy[*t.WorkspaceID] {
		return false
	}
	ws := a.sbWorkspace(*t.WorkspaceID)
	return ws == nil || ws.IsTemporary && !ws.IsWorktree
}

// ux41Name is the new project's name: the thread's title, kept short.
func ux41Name(t *api.Thread) string {
	name, _ := clipChars(strings.TrimSpace(sbTitle(t)), 40)
	if name == "" {
		name = "Project"
	}
	return name
}

// ux41Turn makes t's temporary folder a project.
func (a *App) ux41Turn(t *api.Thread) {
	if !a.ux41Offer(t) || a.client == nil {
		return
	}
	id, name := *t.WorkspaceID, ux41Name(t)
	ux41Busy[id] = true
	cl, ctx := a.client, a.ctx
	go func() {
		ws, err := cl.CVWorkspace(ctx, id)
		if err == nil && (!ws.IsTemporary || ws.IsSession || ws.IsWorktree) {
			err = errors.New(i18n.T("sidebar.contextMenu.notTemporary", "This chat already has a project."))
		}
		if err == nil {
			err = cl.WSUpdateWorkspace(ctx, id, map[string]any{"isTemporary": false, "showInList": true, "name": name})
		}
		a.update(func() {
			delete(ux41Busy, id)
			if err != nil {
				a.showError(err.Error())
				return
			}
			delete(a.cv.ws, id) // the header names the project anew
			a.sbFetchWorkspaces()
			a.showSuccess(i18n.T("sidebar.contextMenu.projectCreated", "Project created"), name)
		})
	}()
}
