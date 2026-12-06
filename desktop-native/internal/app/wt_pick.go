package app

// Existing worktrees (Discord: Lifesign): a project worked on in worktrees
// made outside Alma (`git worktree add`) had only its root in the picker,
// and the Worktree switch made a new one. Under the chosen project the
// card now lists its other git worktrees; picking one starts the chat in
// that folder, as a worktree workspace of the project, with nothing new
// on disk.

import (
	"path/filepath"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// cmpWsTreeBase is the project whose worktrees the card lists: the chosen
// local project, or the project of the chosen worktree; "" for none.
func cmpWsTreeBase(cur *api.CmpWorkspace) string {
	if cur == nil || cur.RemoteHostID != nil || cur.IsTemporary || cur.IsSession {
		return ""
	}
	if cur.IsWorktree {
		if cur.ParentID != nil {
			return *cur.ParentID
		}
		return ""
	}
	return cur.ID
}

// cmpWsTreesLoad fetches the project's worktrees.
func (a *App) cmpWsTreesLoad(base string) {
	w := a.cmpWs()
	if a.client == nil || w.treesBusy[base] {
		return
	}
	if w.trees == nil {
		w.trees, w.treesBusy = map[string][]api.CmpGitWorktree{}, map[string]bool{}
	}
	w.treesBusy[base] = true
	cl := a.client
	go func() {
		list, err := cl.CmpGitWorktrees(a.ctx, base)
		a.update(func() {
			w.treesBusy[base] = false
			if err != nil {
				list = nil
			}
			if list == nil {
				list = []api.CmpGitWorktree{}
			}
			w.trees[base] = list
		})
	}()
}

// cmpWsHasTrees reports whether a project has worktrees besides its own
// folder.
func cmpWsHasTrees(list []api.CmpGitWorktree) bool {
	for _, t := range list {
		if !t.IsMain {
			return true
		}
	}
	return false
}

// cmpWsTreeName names a worktree by its branch, else its folder.
func cmpWsTreeName(t api.CmpGitWorktree) string {
	if t.Branch != nil && *t.Branch != "" {
		return *t.Branch
	}
	return msgBasename(t.Path)
}

// cmpWsTreeRows are the project's other worktrees, under its row.
func (a *App) cmpWsTreeRows(c *ui.Context, p *theme.Palette, key, base string, cur *api.CmpWorkspace, entering bool) {
	w := a.cmpWs()
	list, ok := w.trees[base]
	if !ok {
		a.cmpWsTreesLoad(base)
		return
	}
	for _, t := range list {
		if t.IsMain {
			continue
		}
		path := t.Path
		selected := cur != nil && cur.IsWorktree && filepath.Clean(cur.Path) == filepath.Clean(path)
		row := a.cmpWsRow(c.Key("ws-tree-"+path), p, luGitBranch, cmpWsTreeName(t), "", path, selected, true, func() {
			a.cmpWsAdopt(key, base, path)
		})
		row.Margin(0, 0, 0, 13)
		if w.adopting != "" {
			row.Disabled(true)
		}
		if selected && entering {
			row.ScrollIntoView()
		}
	}
}

// cmpWsAdopt makes the chat work in an existing worktree.
func (a *App) cmpWsAdopt(key, base, path string) {
	w := a.cmpWs()
	if a.client == nil || w.adopting != "" {
		return
	}
	w.adopting = path
	cl := a.client
	go func() {
		ws, err := cl.CmpAdoptWorktree(a.ctx, base, path)
		a.update(func() {
			w.adopting = ""
			if err != nil {
				a.showError(err.Error())
				return
			}
			w.byID[ws.ID] = ws
			a.cmpWsPatch(key, map[string]any{"workspaceId": ws.ID})
			w.p.open = false
			w.p.gen++
		})
	}()
}
