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
	eq(vals(bdPlaceItems(snap, "", false, nil)), []string{"#Workspaces", "alma", "site", "#Folders", "/u/code/alma", "/u/code/site"})
	// A card starts with the board's place.
	eq(vals(bdPlaceItems(snap, "site", true, nil)), []string{"", "#Workspaces", "alma", "site", "#Folders", "/u/code/alma", "/u/code/site"})
	// A value set elsewhere stays listed in its group.
	eq(vals(bdPlaceItems(snap, "gone", false, nil)), []string{"#Workspaces", "gone", "alma", "site", "#Folders", "/u/code/alma", "/u/code/site"})
	eq(vals(bdPlaceItems(snap, "~/x", false, nil)), []string{"#Workspaces", "alma", "site", "#Folders", "~/x", "/u/code/alma", "/u/code/site"})
	// No herdr: only what is set.
	eq(vals(bdPlaceItems(herdr.Snapshot{}, "", false, nil)), nil)
	// Alma's projects follow herdr's folders, once each.
	eq(vals(bdPlaceItems(snap, "", false, []string{"/u/code/site", "/u/p"})), []string{"#Workspaces", "alma", "site", "#Folders", "/u/code/alma", "/u/code/site", "/u/p"})
	eq(vals(bdPlaceItems(herdr.Snapshot{}, "", false, []string{"/u/p"})), []string{"#Folders", "/u/p"})
}

// TestBdBoardHere: the Boards entry shows the board of the project the
// person is in, by workspace name, else by folder (Discord: Sloan).
func TestBdBoardHere(t *testing.T) {
	boards := []bdBoard{{ID: "b1", Workspace: "site"}, {ID: "b2", Cwd: "/u/code/alma/"}, {ID: "b3", Workspace: "alma", Cwd: "/u/x"}}
	for _, c := range []struct {
		h    bdHereAt
		want string
	}{
		{bdHereAt{ws: "site", cwd: "/u/code/site"}, "b1"},
		{bdHereAt{ws: "alma"}, "b3"},
		{bdHereAt{cwd: "/u/code/alma"}, "b2"},
		{bdHereAt{ws: "other", cwd: "/u/code/alma"}, "b2"},
		{bdHereAt{cwd: "/u/x"}, ""},
		{bdHereAt{}, ""},
	} {
		if got := bdBoardHere(boards, c.h); got != c.want {
			t.Errorf("bdBoardHere(%+v) = %q, want %q", c.h, got, c.want)
		}
	}
	if p := (bdHereAt{ws: "w", cwd: "/d"}).place(); p != "w" {
		t.Errorf("place = %q", p)
	}
	if p := (bdHereAt{cwd: "/d"}).place(); p != "/d" {
		t.Errorf("place = %q", p)
	}
}
