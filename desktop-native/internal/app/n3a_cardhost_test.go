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
