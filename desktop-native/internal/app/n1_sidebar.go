package app

import "sort"

// n1SortProjectThreads is projectThreadOrder.ts's sortProjectThreads:
// inside a real project group, favorited (starred) threads come first,
// then the rest, each part newest first, ties by id. The no-project
// group keeps its plain newest-first order.
func (a *App) n1SortProjectThreads(th []int, updated []int64) {
	sort.SliceStable(th, func(i, j int) bool {
		ti, tj := a.sbThread(th[i]), a.sbThread(th[j])
		if ti.IsFavorited != tj.IsFavorited {
			return ti.IsFavorited
		}
		if updated[th[i]] != updated[th[j]] {
			return updated[th[i]] > updated[th[j]]
		}
		return ti.ID < tj.ID
	})
}

// n1SectionsAsFalse seeds m with every project id the saved
// ui.projectSidebarSections knows, as false (expanded). The server
// deep-merges settings, so a key left out keeps its old true and the
// project comes back collapsed (ProjectSidebar.tsx, 2f32f96a).
func (a *App) n1SectionsAsFalse(m map[string]any) {
	if a.settingsTree == nil {
		return
	}
	u, _ := a.settingsTree["ui"].(map[string]any)
	cur, _ := u["projectSidebarSections"].(map[string]any)
	for k := range cur {
		m[k] = false
	}
}
