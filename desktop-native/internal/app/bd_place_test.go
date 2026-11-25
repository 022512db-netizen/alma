package app

import (
	"testing"

	"github.com/yetone/alma/desktop-native/internal/herdr"
)

func TestBdPlaceItems(t *testing.T) {
	snap := herdr.Snapshot{
		Workspaces: []herdr.Workspace{{ID: "w1", Label: "alma"}, {ID: "w2", Label: "site"}, {ID: "w3", Label: "alma"}},
		Panes:      []herdr.Pane{{Cwd: "/u/code/alma"}, {Cwd: "/u/code/alma"}, {Cwd: "/u/code/site"}},
	}
	vals := func(items []tcSelItem) (out []string) {
		for _, it := range items {
			if it.header {
				out = append(out, "#"+it.label)
			} else {
				out = append(out, it.value)
			}
		}
		return out
	}
	eq := func(got, want []string) {
		t.Helper()
		if len(got) != len(want) {
			t.Fatalf("got %q, want %q", got, want)
		}
		for i := range got {
			if got[i] != want[i] {
				t.Fatalf("got %q, want %q", got, want)
			}
		}
	}
	// A board: workspaces (deduped), then folders, busiest first.
	eq(vals(bdPlaceItems(snap, "", false)), []string{"#Workspaces", "alma", "site", "#Folders", "/u/code/alma", "/u/code/site"})
	// A card starts with the board's place.
	eq(vals(bdPlaceItems(snap, "site", true)), []string{"", "#Workspaces", "alma", "site", "#Folders", "/u/code/alma", "/u/code/site"})
	// A value set elsewhere stays listed in its group.
	eq(vals(bdPlaceItems(snap, "gone", false)), []string{"#Workspaces", "gone", "alma", "site", "#Folders", "/u/code/alma", "/u/code/site"})
	eq(vals(bdPlaceItems(snap, "~/x", false)), []string{"#Workspaces", "alma", "site", "#Folders", "~/x", "/u/code/alma", "/u/code/site"})
	// No herdr: only what is set.
	eq(vals(bdPlaceItems(herdr.Snapshot{}, "", false)), nil)
}
