package app

import (
	"context"
	"time"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
)

// "Allow in This Chat" stood until the chat was deleted, with nothing to
// take it back (Discord: humorce): a chat that has one gets "Revoke Tool
// Access" in its menu, and asks again from its next tool.

// cgLoad reads which chats have a standing allowance.
func (a *App) cgLoad(cl *api.Client) {
	if cl == nil {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(a.ctxOrBg(), 15*time.Second)
		defer cancel()
		ids, err := cl.ToolGrants(ctx)
		if err != nil {
			return // an older server has no such list: no item
		}
		a.update(func() {
			a.sb.toolGrants = make(map[string]bool, len(ids))
			for _, id := range ids {
				a.sb.toolGrants[id] = true
			}
		})
	}()
}

// cgRevoke has a chat ask before its tools again.
func (a *App) cgRevoke(id string) {
	cl := a.client
	if cl == nil {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(a.ctxOrBg(), 15*time.Second)
		defer cancel()
		err := cl.RevokeToolGrants(ctx, id)
		a.update(func() {
			if err != nil {
				a.showError(err.Error())
				return
			}
			delete(a.sb.toolGrants, id)
			a.showToast(i18n.T("chat.toolPermission.revoked", "This chat asks before using tools again"))
		})
	}()
}
