package app

import (
	"sort"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// The composer's project picker lists the projects in the order the user
// dragged them into in the sidebar, the ones never placed after them, as
// T3Code's new-thread picker follows its manual project order (#29846).
// Before, the picker kept the server's order, so the project at the top
// of the sidebar could sit anywhere in it.
func (a *App) ux26WsOrdered(l []api.CmpWorkspace) []api.CmpWorkspace {
	order := a.sbProjOrder()
	if len(order) == 0 || len(l) < 2 {
		return l
	}
	rank := make(map[string]int, len(order))
	for i, id := range order {
		rank[id] = i
	}
	out := append([]api.CmpWorkspace(nil), l...)
	sort.SliceStable(out, func(i, j int) bool {
		ri, oki := rank[out[i].ID]
		rj, okj := rank[out[j].ID]
		if oki && okj {
			return ri < rj
		}
		return oki && !okj
	})
	return out
}
