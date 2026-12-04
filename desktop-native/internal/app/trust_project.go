package app

import (
	"slices"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// Trusted projects (X: @fukui_wuzhi): security.trustedWorkspaceIds lists the
// projects whose chats run every tool without asking, a worktree with its
// project (electron/tool-approval.ts shouldSkipApprovalForTrustedWorkspace,
// server-go toolapproval skipsForTrustedWorkspace). The approval card
// grants it, the project's menu turns it on and off.

var luShieldCheck = lucide(`<path d="M20 13c0 5-3.5 7.5-7.66 8.95a1 1 0 0 1-.67-.01C7.5 20.5 4 18 4 13V6a1 1 0 0 1 1-1c2 0 4.5-1.2 6.24-2.72a1.17 1.17 0 0 1 1.52 0C14.51 3.81 17 5 19 5a1 1 0 0 1 1 1z"/><path d="m9 12 2 2 4-4"/>`)

// tpIDs is security.trustedWorkspaceIds as the settings have it now.
func (a *App) tpIDs() []string {
	sec, _ := a.settingsTree["security"].(map[string]any)
	raw, _ := sec["trustedWorkspaceIds"].([]any)
	var ids []string
	for _, v := range raw {
		if s, ok := v.(string); ok && s != "" {
			ids = append(ids, s)
		}
	}
	return ids
}

func (a *App) tpTrusted(wsID string) bool { return slices.Contains(a.tpIDs(), wsID) }

// tpSet trusts a project or stops trusting it: here at once, and on the
// server (msgSetAutoApprove's way). The list goes whole; the server's
// settings merge replaces arrays.
func (a *App) tpSet(wsID string, on bool) {
	ids := slices.DeleteFunc(a.tpIDs(), func(s string) bool { return s == wsID })
	if on {
		ids = append(ids, wsID)
	}
	list := make([]any, len(ids))
	for i, s := range ids {
		list[i] = s
	}
	next, _ := deepCopy(a.settingsTree).(map[string]any)
	if next == nil {
		next = map[string]any{}
	}
	sec, _ := next["security"].(map[string]any)
	if sec == nil {
		sec = map[string]any{}
		next["security"] = sec
	}
	sec["trustedWorkspaceIds"] = list
	a.settingsTree = next
	c := a.client
	if c == nil {
		return
	}
	go func() {
		if err := c.UpdateSettings(a.ctx, map[string]any{"security": map[string]any{"trustedWorkspaceIds": list}}); err != nil {
			a.update(func() { a.showToast(err.Error()) })
		}
	}()
}

// tpTrustable is whether a project can be trusted: a real folder the
// user added, not the default, a temporary or a per-chat workspace.
func tpTrustable(ws *api.Workspace) bool {
	return ws != nil && ws.ID != sbUncat && !ws.IsDefault && !ws.IsTemporary && ws.ShowInList && ws.ArchivedAt == nil
}

// tpProjectOf is the project a thread's tools would trust: its workspace,
// or the project a worktree came from; nil when there is none to trust.
func (a *App) tpProjectOf(threadID string) *api.Workspace {
	t := a.threadByID(threadID)
	if t == nil || t.WorkspaceID == nil {
		return nil
	}
	ws := a.sbWorkspace(*t.WorkspaceID)
	if ws != nil && ws.IsWorktree && ws.ParentWorkspaceID != nil {
		ws = a.sbWorkspace(*ws.ParentWorkspaceID)
	}
	if !tpTrustable(ws) {
		return nil
	}
	return ws
}
