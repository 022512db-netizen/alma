package app

// The dock's keys, after T3Code's terminal.toggle, diff.toggle,
// preview.toggle and rightPanel.toggle: ⌘J opens the dock on Terminal,
// ⌘D on Changes, ⌘⇧J on Preview, and the same key again, on that tab,
// closes it; ⌘⌥B opens or closes it where it was. The dock is a thread's,
// so on a new chat there is nothing to open.

// ux17DockTab is a tab's key: that tab, or closed if it is showing.
func (a *App) ux17DockTab(tab string) {
	if a.current == "" {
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
	if a.current == "" {
		return
	}
	a.artToggle()
}
