package app

import (
	"testing"
	"time"
)

// A reply that lands while the pane is open flows in; history does not.
func TestHdcRevealing(t *testing.T) {
	ps := &hdcPaneSt{arrivedAt: map[string]time.Time{
		"new": time.Now(),
		"old": time.Now().Add(-2 * hdcRevealFor),
	}}
	if !hdcRevealing(ps, "new") {
		t.Error("a reply that just arrived should flow in")
	}
	if hdcRevealing(ps, "old") {
		t.Error("a reply that arrived long ago should be built whole")
	}
	if hdcRevealing(ps, "history") {
		t.Error("history on open should be built whole")
	}
}
