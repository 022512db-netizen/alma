package app

import (
	"testing"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// A message sent in an old thread brings it to the top of the list, under
// the favorites, as the list fetched again would show it; a rename that
// leaves updatedAt alone moves nothing (Discord: Alex).
func TestThreadUpdatedMovesToTop(t *testing.T) {
	a := New()
	a.threadsReady = true
	a.threads = []api.Thread{
		{ID: "fav", IsFavorited: true, UpdatedAt: "2026-11-01T00:00:00.000Z"},
		{ID: "a", UpdatedAt: "2026-11-18T10:00:00.000Z"},
		{ID: "b", UpdatedAt: "2026-11-17T10:00:00.000Z"},
		{ID: "c", UpdatedAt: "2026-11-10T10:00:00.000Z"},
	}
	order := func() string {
		s := ""
		for _, th := range a.threads {
			s += th.ID + " "
		}
		return s
	}
	a.handleEvent(ev("thread_updated", map[string]any{"id": "b", "title": "Renamed", "updatedAt": "2026-11-17T10:00:00.000Z"}))
	if got := order(); got != "fav a b c " {
		t.Fatalf("a rename moved threads: %s", got)
	}
	a.handleEvent(ev("thread_updated", map[string]any{"id": "c", "updatedAt": "2026-11-19T08:00:00.000Z"}))
	if got := order(); got != "fav c a b " {
		t.Fatalf("after a message in c: %s, want fav c a b", got)
	}
	a.handleEvent(ev("thread_updated", map[string]any{"id": "fav", "isFavorited": true, "updatedAt": "2026-11-19T09:00:00.000Z"}))
	if got := order(); got != "fav c a b " {
		t.Fatalf("after a message in the favorite: %s", got)
	}
}
