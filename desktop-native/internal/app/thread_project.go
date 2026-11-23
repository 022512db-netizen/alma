package app

import "github.com/yetone/alma/desktop-native/internal/api"

// threadProject is the name of the project a thread is filed under — the
// root of its workspace (a worktree's parent project), as the Projects
// sidebar groups it — or "" for an uncategorized chat (a session or
// temporary workspace, or none). The palette's thread results and the
// Archived list show it, so a chat found there says where it lives
// (Discord: Lifesign — search found the chat but not its project).
func (a *App) threadProject(id string) string {
	if ws := a.threadProjectWS(id); ws != nil {
		return ws.Name
	}
	return ""
}

// threadProjectWS is the project workspace threadProject names, or nil.
func (a *App) threadProjectWS(id string) *api.Workspace {
	t := a.threadByID(id)
	if t == nil || t.WorkspaceID == nil || *t.WorkspaceID == "" {
		return nil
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
		return nil
	}
	return ws
}
