package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/ledger"
)

func TestDedupeReloadEventAndStitch(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"open","title":"T","messages":[]}`))
	}))
	defer srv.Close()

	a := New()
	a.ctx, a.cancel = context.WithCancel(context.Background())
	defer a.cancel()
	a.post = func(fn func()) {}
	a.client = api.NewClient(srv.URL)
	a.current = "open"
	openTS := a.state("open")
	openTS.lt.turnsKey = "u1"
	bgTS := a.state("bg")
	bgTS.lt.turnsKey = "u2"

	a.handleEvent(ev("thread_messages_reloaded", map[string]any{"threadId": "bg", "removed": 5}))
	if !bgTS.stale || bgTS.lt.turnsKey != "" {
		t.Fatalf("bg state stale=%v turnsKey=%q, want true and empty", bgTS.stale, bgTS.lt.turnsKey)
	}
	a.handleEvent(ev("thread_messages_reloaded", map[string]any{"threadId": "open", "removed": 5}))
	if openTS.lt.turnsKey != "" {
		t.Fatalf("open turnsKey=%q, want empty", openTS.lt.turnsKey)
	}

	// ltStitch drops prefix messages that are no longer on snap's activePath.
	ts := a.state("t-stitch")
	ts.data = &api.ThreadWithMessages{
		Thread: api.Thread{ID: "t-stitch"},
		Messages: []api.Message{
			{ID: "m1"},
			{ID: "dup1"},
			{ID: "dup2"},
			{ID: "m2"},
		},
	}
	off := 1
	snap := &api.ThreadWithMessages{
		Thread: api.Thread{
			ID:       "t-stitch",
			Metadata: json.RawMessage(`{"activePath":["m1","m2"]}`),
		},
		Messages:       []api.Message{{ID: "m2"}},
		MessagesOffset: &off,
	}
	stitched := a.ltStitch(ts, snap)
	if len(stitched.Messages) != 2 || stitched.Messages[0].ID != "m1" || stitched.Messages[1].ID != "m2" {
		t.Fatalf("stitched = %v, want [m1 m2]", stitched.Messages)
	}
}

func TestLedgerBulkDropDoesNotTriggerVanishGuard(t *testing.T) {
	now := int64(1_700_000_000_000)
	l := ledger.New()
	l.Now = func() int64 { return now }

	// Seed 1,200 messages where an early message (#5) was live-written recently,
	// followed by >1,000 older non-live duplicate copies.
	prev := &api.ThreadWithMessages{Thread: api.Thread{ID: "t"}}
	for i := 0; i < 1200; i++ {
		id := fmt.Sprintf("m%04d", i)
		prev.Messages = append(prev.Messages, api.Message{ID: id, ThreadID: "t"})
	}
	l.MarkLiveWrite("m0005")

	// Server snapshot after dedupe keeps only m0000; requestedAt is after the live write.
	snap := &api.ThreadWithMessages{
		Thread:   api.Thread{ID: "t"},
		Messages: []api.Message{{ID: "m0000", ThreadID: "t"}},
	}
	next, dropped := l.ReconcileSnapshot(prev, snap, now+1000)
	if len(next.Messages) != 1 || len(dropped) != 1199 {
		t.Fatalf("reconciled=%d dropped=%d", len(next.Messages), len(dropped))
	}
	if lost := l.FindIllegitimatelyLost(prev, next); len(lost) != 0 {
		t.Fatalf("VanishGuard falsely flagged %d lost messages after bulk dedupe", len(lost))
	}
}
