package app

// ux43. T3Code's thread menu opens Find in thread. Alma had the find bar
// (⌘F, ux12_find.go) but reached it only from the open thread's keys: the
// menu now opens the thread and its find bar in one go.

import "github.com/yetone/alma/desktop-native/internal/api"

var luTextSearch = lucide(`<path d="M21 6H3"></path><path d="M10 12H3"></path><path d="M10 18H3"></path><circle cx="17" cy="15" r="3"></circle><path d="m21 19-1.9-1.9"></path>`)

// ux43Find opens t and its find bar.
func (a *App) ux43Find(t *api.Thread) {
	if a.current != t.ID {
		a.navigate(t.ID)
	}
	a.findOpen()
}
