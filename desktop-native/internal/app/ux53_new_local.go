package app

// New local chat, after T3Code's chat.newLocal: ⌘⇧N starts a new chat in
// the open chat's project, on its own checkout rather than a new
// worktree. From a worktree's chat that is the worktree's project; with
// no chat open, the project the list keeps to.

// ux53NewLocal is ⌘⇧N.
func (a *App) ux53NewLocal() {
	proj := a.ux39Active()
	if p := a.ux53OpenProject(); p != "" {
		proj = p
	}
	a.newChat()
	if proj != "" {
		a.cmpWsPatch("", map[string]any{"workspaceId": proj})
	}
	a.cmpWsPatch("", map[string]any{"metadata": map[string]any{"useWorktree": false}})
}

// ux53OpenProject is the project of the open chat (a worktree's chat
// counts as its project's), "" with none or a temporary one.
func (a *App) ux53OpenProject() string {
	if t := a.threadByID(a.current); t != nil && t.WorkspaceID != nil && *t.WorkspaceID != "" {
		if ws := a.sbWorkspace(a.ux39Root(*t.WorkspaceID)); ws != nil && !ws.IsTemporary {
			return ws.ID
		}
	}
	return ""
}
