package app

import (
	"testing"

	"github.com/yetone/alma/desktop-native/internal/herdr"
)

// A pane id repeats across computers: the card's chat is the one whose
// workspace carries the name the turn printed.
func TestN3aHoldsChat(t *testing.T) {
	snap := herdr.Snapshot{
		Workspaces: []herdr.Workspace{{ID: "w2", Label: "alma"}, {ID: "w3", Label: "Novel Console"}},
		Panes:      []herdr.Pane{{ID: "w2:p31", WorkspaceID: "w2"}, {ID: "w3:p1", WorkspaceID: "w3"}},
	}
	cases := []struct {
		ch   n3aHerdrChat
		want bool
	}{
		{n3aHerdrChat{paneID: "w3:p1", workspace: "Novel Console"}, true},
		{n3aHerdrChat{paneID: "w2:p31", workspace: "Novel Console"}, false},
		{n3aHerdrChat{paneID: "w9:p9", workspace: "alma"}, false},
		{n3aHerdrChat{paneID: "w2:p31", workspace: ""}, true},
	}
	for _, tc := range cases {
		if got := n3aHoldsChat(snap, tc.ch); got != tc.want {
			t.Errorf("n3aHoldsChat(%+v) = %v, want %v", tc.ch, got, tc.want)
		}
	}
}

// A card in a remote chat (the Alma side on the mbp, the Herdr side on
// This computer) looks on the mbp first: its Alma ran the turn, so its
// herdr holds the chat (Discord: pseudoyu, again after 0.4.546).
func TestN3aCardHostOrder(t *testing.T) {
	hs := herdr.HostsState{
		Ready:    true,
		Selected: herdr.LocalHostID,
		Hosts: []herdr.Host{
			{ID: herdr.LocalHostID},
			{ID: "mbp", Remote: true},
			{ID: "nas", Remote: true},
		},
	}
	running := func(id string) bool { return id == "nas" }
	got := n3aCardHostOrder("mbp", hs, running)
	want := []string{"mbp", herdr.LocalHostID, "nas"}
	if len(got) != len(want) {
		t.Fatalf("order = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("order = %v, want %v", got, want)
		}
	}
	hs.Selected = "nas"
	got = n3aCardHostOrder(herdr.LocalHostID, hs, running)
	want = []string{herdr.LocalHostID, "nas"}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("order = %v, want %v", got, want)
	}
}

// A remote chat has no herdr registry of its own: its card falls back to
// the computer the chat is on, never This computer.
func TestN3aCardHostRemoteChatWithoutRegistry(t *testing.T) {
	root := New()
	kid := New()
	kid.rc.parent = root
	kid.rc.host = "mbp"
	host, st := kid.n3aCardHost(n3aHerdrChat{paneID: "w3:p1", workspace: "Novel Console"})
	if host != "mbp" || st != nil {
		t.Fatalf("n3aCardHost = %q, %v; want mbp, nil", host, st)
	}
}
