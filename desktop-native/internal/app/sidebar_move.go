package app

// Move to project (Discord, Lifesign): a conversation went into a project
// only from the CLI (`alma project assign`). The thread menu now has a
// Move to project submenu listing the projects, the most recently used
// first and the thread's own checked; the same list moves a selection
// from the menu of a picked row in Select Mode (GTD's batch menu
// included). A move is the CLI's PUT /api/threads/:id {workspaceId}: the
// server broadcasts thread_updated, so other windows and phones follow.

import (
	"sort"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

var luFolderInput = lucide(`<path d="M2 9V5a2 2 0 0 1 2-2h3.9a2 2 0 0 1 1.69.9l.81 1.2a2 2 0 0 0 1.67.9H20a2 2 0 0 1 2 2v10a2 2 0 0 1-2 2H4a2 2 0 0 1-2-2v-1"></path><path d="M2 13h10"></path><path d="m9 16 3-3-3-3"></path>`)

func mvLabel() string { return i18n.T("sidebar.contextMenu.moveToProject", "Move to project") }

// mvProjects are the projects a thread can move to, the most recently
// used first: a project's last thread activity, else its own update. No
// worktrees, temporary folders or archived projects.
func (a *App) mvProjects() []*api.Workspace {
	last := map[string]time.Time{}
	for i := range a.threads {
		t := &a.threads[i]
		if t.WorkspaceID == nil || *t.WorkspaceID == "" {
			continue
		}
		id := a.ux39Root(*t.WorkspaceID)
		if at := sbParseTime(t.UpdatedAt); at.After(last[id]) {
			last[id] = at
		}
	}
	var out []*api.Workspace
	for _, ws := range a.ux42Projects("") {
		if ws.ArchivedAt != nil && *ws.ArchivedAt != "" {
			continue
		}
		if _, ok := last[ws.ID]; !ok {
			last[ws.ID] = sbParseTime(ws.UpdatedAt)
		}
		out = append(out, ws)
	}
	sort.SliceStable(out, func(i, j int) bool { return last[out[i].ID].After(last[out[j].ID]) })
	return out
}

// mvCurrent is the project t files under, "" for none.
func (a *App) mvCurrent(t *api.Thread) string {
	if t == nil || t.WorkspaceID == nil || *t.WorkspaceID == "" {
		return ""
	}
	return a.ux39Root(*t.WorkspaceID)
}

// mvOffer reports whether t's menu has Move to project: some project other
// than its own, and no turn running in it.
func (a *App) mvOffer(t *api.Thread) bool {
	if t == nil || a.generating[t.ID] {
		return false
	}
	cur := a.mvCurrent(t)
	for _, ws := range a.mvProjects() {
		if ws.ID != cur {
			return true
		}
	}
	return false
}

// mvMove moves threads to project wsID, here at once and on the server; a
// move of the selection leaves Select Mode.
func (a *App) mvMove(ids []string, wsID string) {
	ws := a.sbWorkspace(wsID)
	if ws == nil {
		return
	}
	n := 0
	for _, id := range ids {
		t := a.threadByID(id)
		if t == nil || a.generating[id] || a.mvCurrent(t) == wsID {
			continue
		}
		v := wsID
		t.WorkspaceID = &v
		if ts := a.states[id]; ts != nil && ts.data != nil {
			next := *ts.data
			next.WorkspaceID = &v
			ts.data = &next
		}
		a.sbUpdateThread(id, map[string]any{"workspaceId": wsID, "skipUpdatedAt": true})
		n++
	}
	if a.selectMode && (len(ids) > 1 || len(ids) == 1 && a.selected[ids[0]]) {
		a.selectMode, a.selected = false, map[string]bool{}
	}
	if n == 0 {
		return
	}
	a.sbTouch()
	a.showSuccess(i18n.T("sidebar.contextMenu.movedToProject", "Moved to {{name}}", "name", sbWsName(ws)), "")
}

// mvItems lists the projects, cur checked and not pickable; pick gets the
// chosen one. wrap lets the caller hook each item (keyboard focus).
func (a *App) mvItems(c *ui.Context, p *theme.Palette, cur string, wrap func(key string, b ui.Element) ui.Element, pick func(id string)) {
	list := a.mvProjects()
	ui.Scroll(c.Key("mv-list")).MaxHeight(300).Children(func() {
		for _, ws := range list {
			on := ws.ID == cur
			fg, iconFg := p.Foreground, p.MutedForeground
			var tr func()
			if on {
				fg = p.MutedForeground
				tr = func() { ui.Icon(c, luCheck).Size(13, 13).TextColor(p.MutedForeground).Shrink(0).MarginStart(6.5) }
			}
			key := "mv-" + ws.ID
			b := wrap(key, sbMenuItem(c, p, key, luFolder, iconFg, sbWsName(ws), fg, tr).Disabled(on))
			if !on && b.Clicked() {
				pick(ws.ID)
			}
		}
	})
}

// mvSelRowMenu opens the selection's menu on a Select Mode row's
// right-click, picking the row first.
func (a *App) mvSelRowMenu(row ui.Element, id string) {
	if !row.RightClicked() {
		return
	}
	a.selected[id] = true
	b := row.Bounds()
	x, y, _ := row.PointerPosition()
	a.sbOpenMenu(id, b.X+x, b.Y+y)
}

// mvBatchItems is the selection's menu outside GTD (which has its own):
// Move to project, the bar's Favorite and Delete.
func (a *App) mvBatchItems(c *ui.Context, p *theme.Palette, item func(key string, icon *ui.SVG, iconFg ui.Color, label string, fg ui.Color) bool, sub func(key string, icon *ui.SVG, label string), close func()) {
	ids := a.sbSelectedIDs()
	if len(a.mvProjects()) > 0 {
		sub("bmove", luFolderInput, mvLabel())
	}
	if item("bfav", luStar, p.Foreground, sbSelFavLabel(a.sbAllFavorited(ids)), p.Foreground) {
		a.sbFavoriteSelected(ids)
		close()
	}
	menuSeparator(c, p)
	label := i18n.T("sidebar.gtd.deleteSelected", "Delete Selected", "count", len(ids))
	if sbMenuItem(c, p, "bdel", luTrash2, p.Destructive, label, p.Destructive, nil).Margin(0).Clicked() && a.sb.menu != nil {
		a.sb.batch = true
		close()
	}
}
