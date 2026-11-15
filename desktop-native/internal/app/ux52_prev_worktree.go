package app

import (
	"github.com/yetone/alma/desktop-native/internal/i18n"
)

// Previous worktree, after T3Code's composer.previousWorktree: ⌘⇧L starts
// a new chat in the worktree worked in most recently, other than the open
// chat's, to carry on where that branch left off. It keeps to the open
// chat's project, or to the project the list keeps to.

// ux52Prev is the worktree ⌘⇧L starts in, "" for none.
func (a *App) ux52Prev() string {
	base, cur := a.ux39Active(), ""
	if t := a.threadByID(a.current); t != nil && t.WorkspaceID != nil && *t.WorkspaceID != "" {
		cur = *t.WorkspaceID
		base = a.ux39Root(cur)
	}
	best, at := "", ""
	for i := range a.threads {
		t := &a.threads[i]
		if t.ID == a.current || t.WorkspaceID == nil || *t.WorkspaceID == cur || t.UpdatedAt <= at {
			continue
		}
		ws := a.sbWorkspace(*t.WorkspaceID)
		if ws == nil || !ws.IsWorktree || base != "" && a.ux39Root(ws.ID) != base {
			continue
		}
		best, at = ws.ID, t.UpdatedAt
	}
	return best
}

// ux52NewInPrev is ⌘⇧L.
func (a *App) ux52NewInPrev() {
	id := a.ux52Prev()
	if id == "" {
		a.showToast(i18n.T("chat.noPreviousWorktree", "No other worktree to go back to"))
		return
	}
	a.sbNewThreadIn(id)
}
