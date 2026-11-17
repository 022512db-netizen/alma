package app

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// A reply that finishes in a snoozed thread raises no notification; one
// in a thread that is not snoozed does (after T3Code #27458).
func TestReplyInSnoozedThreadNotifiesNot(t *testing.T) {
	defer func(o *App) { qwNt.owner = o }(qwNt.owner)
	until := time.Now().Add(time.Hour).UTC().Format(time.RFC3339)
	a := &App{threads: []api.Thread{
		{ID: "z", Metadata: json.RawMessage(`{"snoozedUntil":"` + until + `"}`)},
		{ID: "w"},
	}}
	ev := func(id string) api.Event {
		d, _ := json.Marshal(map[string]any{"threadId": id, "assistantMessageId": "m"})
		return api.Event{Type: "generation_completed", Data: d}
	}
	qwNt.owner = nil
	a.qwNtOnEvent(ev("z"))
	if qwNt.owner != nil {
		t.Fatal("a reply in a snoozed thread went on to notify")
	}
	a.qwNtOnEvent(ev("w")) // no client: the fetch is skipped after the claim
	if qwNt.owner != a {
		t.Fatal("a reply in an awake thread did not notify")
	}
}
