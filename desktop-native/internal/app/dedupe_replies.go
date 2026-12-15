package app

import (
	"strconv"

	"github.com/yetone/alma/desktop-native/internal/i18n"
)

// dedupeReplies calls POST /api/threads/:id/dedupe-replies for either the whole
// thread (messageID == "") or the duplicate block of one assistant reply, then
// refreshes the thread cleanly and shows toast feedback.
func (a *App) dedupeReplies(threadID, messageID string) {
	c := a.client
	if c == nil || threadID == "" {
		return
	}
	go func() {
		res, err := c.DedupeReplies(a.ctx, threadID, messageID)
		a.update(func() {
			if err != nil {
				a.pushToast(toastError, i18n.T("chat.dedupeReplies.failed", "Couldn't remove duplicate replies"), err.Error())
				return
			}
			if res.Removed <= 0 {
				a.showToast(i18n.T("chat.dedupeReplies.none", "No duplicate replies found"))
				return
			}
			if ts := a.states[threadID]; ts != nil {
				ts.lt.turnsKey = ""
			}
			a.refetchLive(threadID)
			if res.Removed == 1 {
				a.showSuccess(i18n.T("chat.dedupeReplies.removedOne", "Removed 1 duplicate reply"), "")
			} else {
				a.showSuccess(i18n.T("chat.dedupeReplies.removed", "Removed {{count}} duplicate replies", "count", strconv.Itoa(res.Removed)), "")
			}
		})
	}()
}
