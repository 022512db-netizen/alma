package app

import (
	"github.com/egoist/mygo/ui"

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
	t := a.threadByID(a.current)
	if t == nil || t.WorkspaceID == nil || *t.WorkspaceID == "" {
		a.showToast(i18n.T("chat.noPullRequest", "This chat has no pull request"))
		return
	}
	ws := *t.WorkspaceID
	if s := a.artS(); s.wsID == ws && s.gitp.ws == ws && s.gitp.pr != nil && s.gitp.pr.Number > 0 {
		ux51Copy = "#" + itoa(s.gitp.pr.Number)
		a.ux51Flush(c)
		return
	}
	cl, ctx := a.client, a.ctx
	if cl == nil {
		return
	}
	go func() {
		pr, err := cl.ArtPR(ctx, ws)
		a.update(func() {
			if err != nil || pr == nil || pr.Number == 0 {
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
	a.showSuccess(i18n.T("chat.prNumberCopied", "PR number copied"), ux51Copy)
	ux51Copy = ""
}
