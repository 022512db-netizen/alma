package app

// T3Code: a message sent while the agent waits for approval redirects it —
// the waiting calls are declined and the message goes in. Alma steered the
// message into the turn, where it sat behind the blocked tool until the card
// was answered: typing "no, use make clean" did nothing until Deny.

import (
	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
)

// ux30Waiting is the approvals threadID's turn is blocked on.
func (a *App) ux30Waiting(threadID string) []api.ApprovalRequest {
	if a.msgPend == nil || threadID == "" {
		return nil
	}
	var out []api.ApprovalRequest
	for _, r := range a.msgPend.approvals {
		if r.ThreadID == threadID {
			out = append(out, r)
		}
	}
	return out
}

// ux30Redirect declines what threadID waits on before a message to it is
// steered in, so the agent reads the message next instead of after a click.
func (a *App) ux30Redirect(threadID string) {
	if !a.generating[threadID] {
		return
	}
	for _, r := range a.ux30Waiting(threadID) {
		a.msgRespondApproval(&r, api.ApprovalResponse{Action: "deny"})
	}
}

// ux30Placeholder says, while a call waits, that typing redirects.
func (a *App) ux30Placeholder(ph string, home bool) string {
	if home || len(a.ux30Waiting(a.current)) == 0 {
		return ph
	}
	return i18n.T("chat.redirectPlaceholder", "Or tell it what to do instead…")
}
