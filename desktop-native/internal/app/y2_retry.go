package app

// y2_retry.go: Chat.tsx's retryingMessageId. A retry of an assistant
// message hides it (and what follows) at once, so the typing row stands in
// for the reply until the replacement lands, and tells the thread's ledger
// that the message's coming removal is expected (markPendingReplacement).

import "github.com/yetone/alma/desktop-native/internal/api"

// y2RetryStart is handleRetryStart: mark the pending replacement, hide the
// message, and clear the last turn's analysis stages so the typing row
// does not flash them.
func (a *App) y2RetryStart(threadID, msgID string) {
	if msgID == "" {
		return
	}
	a.state(threadID).ledger.MarkPendingReplacement(msgID)
	if threadID != a.current {
		return
	}
	a.y2Sync()
	a.y2.retrying = msgID
	a.y2ClearStages()
}

// y2RetryDone clears retryingMessageId when the turn completes or fails,
// re-arming the vanish guard for the message (clearPendingReplacement).
func (a *App) y2RetryDone() {
	if id := a.y2.retrying; id != "" {
		a.y2.retrying = ""
		if ts := a.states[a.y2.thread]; ts != nil {
			ts.ledger.ClearPendingReplacement(id)
		}
	}
}

// y2VisibleMsgs is visibleMessages: the messages before the one being
// retried. Once that message has left the thread (replaced by the new
// response) the retry ends, deliberately without clearPendingReplacement:
// the completion and error paths clear it, and the entry self-expires.
func (a *App) y2VisibleMsgs(ts *threadState, msgs []api.Message) []api.Message {
	a.y2Sync()
	id := a.y2.retrying
	if id == "" || ts.id != a.current {
		return msgs
	}
	for i := range msgs {
		if msgs[i].ID == id {
			return msgs[:i]
		}
	}
	a.y2.retrying = ""
	return msgs
}
