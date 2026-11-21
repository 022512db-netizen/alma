//go:build e2e

package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// TestE2EHdsSearch: the herdr chat list's search field narrows the list
// to the chats that match, says so when none does, and Esc empties it,
// then closes it.
func TestE2EHdsSearch(t *testing.T) {
	e := hdcE2ESetup(t, true)
	tt := e.tt
	e.until(t, "chat list", func() bool { return tt.HasText("review") })
	before := len(tt.FindAll("review")) + len(tt.FindAll("claude"))
	t.Logf("texts: %v (%d)", tt.Texts(), before)

	e.a.hdsOpenSearch()
	e.idle(400 * time.Millisecond)
	if !tt.HasText("Search chats") {
		t.Fatalf("no search field; texts: %v", tt.Texts())
	}
	tt.Type("revi")
	e.idle(600 * time.Millisecond)
	shot(t, tt, "hds-search-found")
	if !e.a.hds.searchOpen || e.a.hds.search != "revi" {
		t.Fatalf("query = %q open=%v", e.a.hds.search, e.a.hds.searchOpen)
	}
	if tt.HasText("No matching chats") {
		t.Fatalf("revi found nothing; texts: %v", tt.Texts())
	}

	tt.Type("zzz")
	e.idle(600 * time.Millisecond)
	shot(t, tt, "hds-search-none")
	if !tt.HasText("No matching chats") {
		t.Fatalf("no empty state; texts: %v", tt.Texts())
	}

	tt.Key(0, ui.KeyEscape)
	e.idle(400 * time.Millisecond)
	if e.a.hds.search != "" || !e.a.hds.searchOpen {
		t.Fatalf("first Esc: query %q open %v, want empty and open", e.a.hds.search, e.a.hds.searchOpen)
	}
	if tt.HasText("No matching chats") {
		t.Fatal("the full list did not come back")
	}
	tt.Key(0, ui.KeyEscape)
	e.idle(600 * time.Millisecond)
	if e.a.hds.searchOpen || tt.HasText("Search chats") {
		t.Fatal("second Esc did not close the field")
	}
}
