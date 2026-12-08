package app

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// A reply read on the phone is read here too: thread_read clears the dot,
// and a dot whose thread was read elsewhere while the app was closed goes
// when the list loads (Discord: Been).
func TestReadSyncAcrossDevices(t *testing.T) {
	a, _ := liveApp()
	a.current = ""
	a.handleEvent(ev("generation_completed", map[string]any{"threadId": "t1"}))
	if !a.unread["t1"] {
		t.Fatal("finished turn not marked unread")
	}
	a.handleEvent(ev("thread_read", map[string]any{"threadId": "t1", "at": 1}))
	if a.unread["t1"] {
		t.Fatal("thread_read from another device left the dot")
	}

	// Marked unread by hand while open: another device's read leaves it.
	a.current = "t1"
	a.ux36SetUnread([]string{"t1"}, true)
	a.handleEvent(ev("thread_read", map[string]any{"threadId": "t1"}))
	if !a.unread["t1"] {
		t.Fatal("thread_read cleared a dot set by hand on the open thread")
	}
	ux36Held = ""

	up := time.Date(2026, 12, 9, 1, 0, 0, 0, time.UTC)
	meta := func(at time.Time) json.RawMessage {
		b, _ := json.Marshal(map[string]any{"readAt": at.UnixMilli()})
		return b
	}
	a.unread = map[string]bool{"read": true, "newer": true, "never": true}
	a.rsApplyReadAt([]api.Thread{
		{ID: "read", UpdatedAt: up.Format(time.RFC3339Nano), Metadata: meta(up.Add(time.Minute))},
		{ID: "newer", UpdatedAt: up.Format(time.RFC3339Nano), Metadata: meta(up.Add(-time.Minute))},
		{ID: "never", UpdatedAt: up.Format(time.RFC3339Nano)},
	})
	if a.unread["read"] || !a.unread["newer"] || !a.unread["never"] {
		t.Fatalf("after readAt: %v", a.unread)
	}
}
