package app

import "slices"

// ux25MoveProjectTop is the project menu's "Move to top" (T3Code pins its
// favorite projects): the project leads the sidebar's custom order, as a
// header dragged there would (w8_dnd.go).
func (a *App) ux25MoveProjectTop(id string) {
	cur := a.w8ProjCurrent()
	i := slices.Index(cur, id)
	if i <= 0 {
		return
	}
	next := append([]string{id}, slices.Delete(slices.Clone(cur), i, i+1)...)
	if a.settingsTree == nil {
		a.settingsTree = map[string]any{}
	}
	if _, ok := a.settingsTree["ui"].(map[string]any); !ok && !a.rcRemote() {
		a.settingsTree["ui"] = map[string]any{}
	}
	a.w8ProjSave(next)
	a.sb.proj.rev++
}

// ux25ProjectFirst reports whether id already leads the sidebar.
func (a *App) ux25ProjectFirst(id string) bool {
	cur := a.w8ProjCurrent()
	return len(cur) == 0 || cur[0] == id
}
