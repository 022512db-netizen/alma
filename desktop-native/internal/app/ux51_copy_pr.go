package app

import (
	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
)

// Copy PR number, after T3Code's pullRequest.copyNumber: ⌘⇧K puts the
// open chat's pull request on the clipboard as #123, to mention it in a
// commit or another chat. The dock's Git tab already knows the PR when it
// shows the chat's workspace; otherwise gh is asked.

// ux51Copy is a number fetched off the frame, copied on the next one.
var ux51Copy string

// ux51CopyPR copies the open chat's PR number.
func (a *App) ux51CopyPR(c *ui.Context) {
	ws, cl, cwd := "", a.client, ""
	if t := a.threadByID(a.current); t != nil && t.WorkspaceID != nil {
		ws = *t.WorkspaceID
	} else if own := a.artOwner(); a.artHdMode() && own != "" {
		// A herdr chat's PR is its folder's, the dock's workspace, on the
		// pane's computer (hd_art.go). A dock not bound to it yet (never
		// opened) has the folder looked up first.
		s := a.artS()
		if s.threadID == own && s.wsID != "" {
			ws, cl = s.wsID, s.cl(a)
		} else if sel := a.hdcSelection(); sel != nil {
			cwd = sel.Pane.Cwd
			if rc, err := a.artHdClient(s, sel); err != nil {
				cl = nil
			} else if rc != nil {
				cl = rc
			}
		}
	}
	if ws == "" && cwd == "" {
		a.showToast(i18n.T("chat.noPullRequest", "This chat has no pull request"))
		return
	}
	if s := a.artS(); ws != "" && s.wsID == ws && s.gitp.ws == ws && s.gitp.pr != nil && s.gitp.pr.Number > 0 {
		ux51Copy = "#" + itoa(s.gitp.pr.Number)
		a.ux51Flush(c)
		return
	}
	ctx := a.ctx
	if cl == nil {
		a.showError(i18n.T("artifactsUi.hdUnavailable", "This chat's folder can't be opened from here."))
		return
	}
	go func() {
		id := ws
		if id == "" {
			if w, err := cl.ArtWorkspaceForPath(ctx, cwd); err == nil && w != nil {
				id = w.ID
			}
		}
		var pr *api.ArtPRInfo
		var err error
		if id != "" {
			pr, err = cl.ArtPR(ctx, id)
		}
		a.update(func() {
			if id == "" || err != nil || pr == nil || pr.Number == 0 {
				a.showToast(i18n.T("chat.noPullRequest", "This chat has no pull request"))
				return
			}
			ux51Copy = "#" + itoa(pr.Number)
		})
	}()
}

// ux51Flush writes a pending number to the clipboard.
func (a *App) ux51Flush(c *ui.Context) {
	if ux51Copy == "" {
		return
	}
	c.WriteClipboard(ux51Copy)
	ux51Copy = ""
}
