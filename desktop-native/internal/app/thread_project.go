package app

// threadProject is the name of the project a thread is filed under — the
// root of its workspace (a worktree's parent project), as the Projects
// sidebar groups it — or "" for an uncategorized chat (a session or
// temporary workspace, or none). The palette's thread results and the
// Archived list show it, so a chat found there says where it lives
// (Discord: Lifesign — search found the chat but not its project).
func (a *App) threadProject(id string) string {
	t := a.threadByID(id)
	if t == nil || t.WorkspaceID == nil || *t.WorkspaceID == "" {
		return ""
	}
	ws := a.sbWorkspace(*t.WorkspaceID)
	for n := 0; n < 16 && ws != nil && ws.ParentWorkspaceID != nil; n++ {
		p := a.sbWorkspace(*ws.ParentWorkspaceID)
		if p == nil {
			break
		}
		ws = p
	}
	if ws == nil || ws.IsTemporary {
		return ""
	}
	return ws.Name
}
