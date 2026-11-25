package app

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// A restored thread comes back into the sidebar although its delete left
// a tombstone, whether the restore's reply or thread_created comes first.
func TestTrashRestoreClearsTombstone(t *testing.T) {
	a := New()
	a.threads = []api.Thread{{ID: "keep", Title: "Keep", UpdatedAt: "2026-11-20T10:00:00.000Z"}}
	a.threads = append(a.threads, api.Thread{ID: "x", Title: "Trip", UpdatedAt: "2026-11-24T10:00:00.000Z"})
	a.removeThread("x")
	a.mergeThreadMeta(api.Thread{ID: "x", Title: "Trip (late echo)"})
	if a.threadByID("x") != nil {
		t.Fatal("a late echo revived a deleted thread")
	}
	a.trashUpsert(api.Thread{ID: "x", Title: "Trip", UpdatedAt: "2026-11-24T10:00:00.000Z"})
	if th := a.threadByID("x"); th == nil || th.Title != "Trip" {
		t.Fatalf("restore: %+v", a.threads)
	}
	if a.threads[0].ID != "x" {
		t.Fatalf("order: %+v", a.threads)
	}

	a.removeThread("x")
	data, _ := json.Marshal(api.Thread{ID: "x", Title: "Trip", UpdatedAt: "2026-11-24T10:00:00.000Z"})
	a.handleEvent(api.Event{Type: "thread_created", Data: data})
	if a.threadByID("x") == nil {
		t.Fatal("thread_created after a restore elsewhere was dropped")
	}
	a.trashUpsert(api.Thread{ID: "x", Title: "Trip", UpdatedAt: "2026-11-24T10:00:00.000Z"}) // the reply after the event
	n := 0
	for _, th := range a.threads {
		if th.ID == "x" {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("restored twice: %+v", a.threads)
	}
}

func TestTrashDaysLeftLabel(t *testing.T) {
	now := time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		left time.Duration
		want string
	}{
		{30 * 24 * time.Hour, "30 days left"},
		{36 * time.Hour, "2 days left"},
		{5 * time.Hour, "1 day left"},
		{-time.Hour, "1 day left"}, // due, not purged yet
	} {
		if got := trashDaysLeft(api.TrashedThread{ExpiresAt: now.Add(tc.left)}, now); got != tc.want {
			t.Errorf("%v: %q, want %q", tc.left, got, tc.want)
		}
	}
	if got := trashTitle(api.TrashedThread{}); got != api.NewThreadTitle {
		t.Errorf("untitled: %q", got)
	}
}
