package app

import (
	"strings"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// The dock's keys, after T3Code's terminal.toggle, diff.toggle,
// preview.toggle and rightPanel.toggle: ⌘J opens the dock on Terminal,
// ⌘D on Changes, ⌘⇧J on Preview, and the same key again, on that tab,
// closes it; ⌘⌥B opens or closes it where it was. ⌘P is T3Code's file
// picker: Files, the explorer's filter focused, Enter opening the first
// match. The dock is a thread's or a herdr chat's,
// so on a new chat there is nothing to open.

// ux17DockTab is a tab's key: that tab, or closed if it is showing.
func (a *App) ux17DockTab(tab string) {
	if a.artOwner() == "" { // a thread, or a herdr chat with a folder (hd_art.go)
		return
	}
	s := a.artS()
	if s.open && s.tab == tab {
		a.artSetOpen(false)
		return
	}
	a.artOpen(tab)
}

// ux17DockToggle is ⌘⌥B.
func (a *App) ux17DockToggle() {
	if a.artOwner() == "" { // a thread, or a herdr chat with a folder (hd_art.go)
		return
	}
	a.artToggle()
}

// ux17DockFill is ⌘⌥F (toggleDockFill): the fill button's key. On a chat
// whose dock is closed it opens the dock filled.
func (a *App) ux17DockFill() {
	if a.artOwner() == "" { // a thread, or a herdr chat with a folder (hd_art.go)
		return
	}
	if a.bpFocusActive() {
		a.artSetFill(false)
		return
	}
	if !a.artS().open {
		a.artSetOpen(true)
	}
	a.artSetFill(true)
}

// ux17FilePicker is ⌘P: the Files tab with the filter focused, or, when
// that is already up, closed.
func (a *App) ux17FilePicker() {
	if a.artOwner() == "" { // a thread, or a herdr chat with a folder (hd_art.go)
		return
	}
	s := a.artS()
	st := &s.files
	if s.open && s.tab == artTabFiles && st.filterOpen {
		st.filterOpen, st.query = false, ""
		a.artSetOpen(false)
		return
	}
	a.artOpen(artTabFiles)
	if s.explorerCollapsed {
		a.artSetExplorerCollapsed(s, false)
	}
	st.filterOpen, st.filterFocus = true, true
}

// ux17FirstFile is the file Enter opens from the filter: the shallowest
// whose name has the query's last word, else the shallowest of all, as a
// quick-open list ranks "app.go" over src/deep/app_test.go.
func ux17FirstFile(nodes []*api.ArtFileNode, query string) string {
	toks := artFilterTokens(query)
	last := ""
	if len(toks) > 0 {
		last = strings.ToLower(toks[len(toks)-1])
		if i := strings.LastIndex(last, "/"); i >= 0 {
			last = last[i+1:]
		}
	}
	first := ""
	for level := nodes; len(level) > 0; {
		var next []*api.ArtFileNode
		for _, n := range level {
			if n.Type == "directory" {
				next = append(next, n.Children...)
				continue
			}
			if last != "" && strings.Contains(strings.ToLower(n.Name), last) {
				return n.Path
			}
			if first == "" {
				first = n.Path
			}
		}
		level = next
	}
	return first
}

// ux17BranchPicker is ⌘⇧G (T3Code's composer.branch): the panel's Commit
// tab with the branch picker open, its box focused to find or create a
// branch; again, closed.
func (a *App) ux17BranchPicker() {
	if a.artOwner() == "" { // a thread, or a herdr chat with a folder (hd_art.go)
		return
	}
	s := a.artS()
	st := &s.gitp
	if s.open && s.tab == artTabCommit && st.branchOpen {
		st.branchOpen = false
		return
	}
	a.artOpen(artTabCommit)
	s.branchReq = true // the tab opens it once bound to the workspace
}
