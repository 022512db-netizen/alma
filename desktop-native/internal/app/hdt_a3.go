package app

import "strings"

// hdtDockLanded is simulator-window.ts dock + App.tsx's onDock: the main
// window comes forward and, when it is not on an agents path, goes to
// /agents so the docked device lands beside the agent chat.
func (a *App) hdtDockLanded() {
	a.menusShowWindow()
	if r := a.cvRoute(); r != "/agents" && !strings.HasPrefix(r, "/agents/") {
		a.navigate("/agents")
	}
}
