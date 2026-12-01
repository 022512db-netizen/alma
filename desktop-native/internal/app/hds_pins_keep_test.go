package app

import (
	"testing"

	"github.com/yetone/alma/desktop-native/internal/herdr"
)

// Herdr Core restarting shows no tab until its terminals are back: a pin is
// never dropped for a tab a snapshot lacks, only when its chat is archived.
func TestHdsPinsSurviveMissingTab(t *testing.T) {
	a, _ := liveApp()
	const host = "pins-keep-test"
	a.hdsSaveLocalPins(host, []string{"w1:t1", "w1:t2"})
	t.Cleanup(func() { a.hdsSaveLocalPins(host, nil) })

	restarting := herdr.Snapshot{}
	a.hdsUnpinArchived(host, restarting, "p1")
	if got := a.hdsPinnedTabs(host); len(got) != 2 {
		t.Fatalf("pins with the tabs not back yet: %q", got)
	}

	back := herdr.Snapshot{Panes: []herdr.Pane{
		{ID: "p1", TabID: "w1:t1"},
		{ID: "p2", TabID: "w1:t2"}, {ID: "p3", TabID: "w1:t2"},
	}}
	a.hdsUnpinArchived(host, back, "p2") // one of two agents in its tab
	if got := a.hdsPinnedTabs(host); len(got) != 2 {
		t.Fatalf("archiving one agent of a tab unpinned it: %q", got)
	}
	a.hdsUnpinArchived(host, back, "p1")
	if got := a.hdsPinnedTabs(host); len(got) != 1 || got[0] != "w1:t2" {
		t.Fatalf("pins after archiving w1:t1: %q", got)
	}
}
