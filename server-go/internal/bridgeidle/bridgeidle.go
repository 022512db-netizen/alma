// Package bridgeidle is G405 (yetone/alma-releases#965): the channel
// bridges' generation idle watchdog no longer re-sends a reply the chat
// already has.
//
// Node's bridges (feishu-bridge.ts, discord-bridge.ts, message-bridge.ts),
// and the Go ports of them, give up on a turn after 5 minutes without a
// delta (15 with a tool in use) and send the thread's last assistant
// message as the reply. Two ways that message is one the chat already got:
//
//   - the turn is still running: a stalled stream is retried after the
//     inactivity timeout (5 minutes by default), so the watchdog fires while
//     the retry waits, and the retried turn later delivers its own reply;
//   - the turn wrote no assistant row yet (or the failed attempt's empty row
//     was discarded), so the last assistant message is the previous turn's
//     reply, delivered when that turn ended.
//
// One stalled turn on a slow local model put the same text into a Feishu
// chat once per retry round. Now the watchdog waits while the server still
// runs the thread's turn (either owner, up to an hour idle), and its
// recovery sends only an assistant row newer than the thread's last user
// row.
//
// Kill switch ALMA_NODE_BRIDGE_IDLE_RESEND=1: the watchdog fires and
// re-sends as before.
package bridgeidle

import (
	"database/sql"
	"os"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/threadshttp"
)

// HoldCapMS is how long a turn the server still runs may stay silent
// before the watchdog gives up on it anyway.
const HoldCapMS = 60 * 60 * 1000

// Off is the kill switch.
func Off() bool { return os.Getenv("ALMA_NODE_BRIDGE_IDLE_RESEND") == "1" }

// Hold: the watchdog keeps waiting, the thread's turn being still running
// (generating nil: the server cannot tell, the watchdog fires).
func Hold(generating func(threadID string) bool, threadID string, idleMS int64) bool {
	return !Off() && generating != nil && idleMS < HoldCapMS && generating(threadID)
}

// TurnReply is the thread's last top-level assistant message when no user
// message comes after it: the reply of the turn the watchdog watches. stale
// is true when the last top-level assistant message is an earlier turn's
// (msg nil then). Subagent rows (parentToolCallId set) are ignored so a
// subagent transcript never masquerades as the turn's reply. With the kill
// switch on it is Node's lastAssistant (still skipping subagent rows).
func TurnReply(db *sql.DB, threadID string) (msg *jsonx.Object, stale bool, err error) {
	_, msg, stale, err = TurnReplyRow(db, threadID)
	return msg, stale, err
}

// TurnReplyRow is TurnReply plus the matched row's id, so the watchdog can
// record the delivered message id against a late generation_completed.
func TurnReplyRow(db *sql.DB, threadID string) (id string, msg *jsonx.Object, stale bool, err error) {
	rows, err := threadshttp.ThreadMessages(db, threadID)
	if err != nil {
		return "", nil, false, err
	}
	sawUser := false
	for i := len(rows) - 1; i >= 0; i-- {
		row, _ := jsonx.AsObject(rows[i])
		if row == nil || jsonx.Truthy(row.Val("parentToolCallId")) {
			continue
		}
		v := row.Val("message")
		if s, ok := v.(string); ok {
			if p, err := jsonx.Parse([]byte(s)); err == nil {
				v = p
			}
		}
		m, ok := jsonx.AsObject(v)
		if !ok {
			continue
		}
		switch m.Val("role") {
		case "user":
			sawUser = true
		case "assistant":
			if sawUser && !Off() {
				return "", nil, true, nil
			}
			return jsonx.ToString(row.Val("id")), m, false, nil
		}
	}
	return "", nil, false, nil
}
