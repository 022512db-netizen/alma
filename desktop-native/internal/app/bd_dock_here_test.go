package app

import (
	"testing"

	"github.com/yetone/alma/desktop-native/internal/herdr"
)

// TestBdPaneHere: a herdr pane is in its workspace (folded ones too), by
// name and folder; one on another computer is keyed by that computer,
// without its folder.
func TestBdPaneHere(t *testing.T) {
	snap := herdr.Snapshot{Workspaces: []herdr.Workspace{
		{ID: "w1", Label: "alma"},
		{ID: "w2", Label: "herdr", Also: []string{"w3"}},
	}}
	got := bdPaneHere(snap, herdr.LocalHostID, herdr.Pane{ID: "p", WorkspaceID: "w3", Cwd: "/code/herdr"})
	if got != (bdHereAt{ws: "herdr", cwd: "/code/herdr"}) {
		t.Errorf("folded workspace: %+v", got)
	}
	r := bdPaneHere(snap, "mini", herdr.Pane{ID: "p", WorkspaceID: "w1", Cwd: "/Users/me/alma"})
	if r != (bdHereAt{ws: "alma", host: "mini"}) {
		t.Errorf("remote pane: %+v", r)
	}
	l := bdHereAt{ws: "alma", cwd: "/code/alma"}
	if bdDockScope(true, r) == bdDockScope(true, l) {
		t.Error("a workspace on another computer shares this one's dock board")
	}
	if got := bdDockScope(true, l); got != "herdr:ws:alma" {
		t.Errorf("this computer's scope changed: %q (picks remembered before would be lost)", got)
	}
}

// TestBdDockHereFollowsSelection: the dock beside a herdr chat is where
// the chat it belongs to is, not the pane last seen live (a.hds.held),
// which stayed on workspace A while B's conversation, not listed yet, or
// on another computer, was open (X: @JonahFu).
func TestBdDockHereFollowsSelection(t *testing.T) {
	a := &App{}
	t.Cleanup(func() {
		hdcTestSelect = nil
		hdGlueMu.Lock()
		delete(hdGlues, a)
		hdGlueMu.Unlock()
	})
	a.hds.held = &herdr.Pane{ID: "pa", WorkspaceID: "wa", Cwd: "/code/a"}
	a.hds.heldHost = herdr.LocalHostID
	cur := herdr.Pane{ID: "pb", WorkspaceID: "wb", Cwd: "/code/b"}
	host := herdr.LocalHostID
	hdcTestSelect = func(*App) *hdcSel { return &hdcSel{HostID: host, Raw: cur} }
	s := &artState{hd: true}
	if got := a.bdDockHere(s); got.cwd != "/code/b" {
		t.Fatalf("dock beside B is at %+v, want B's folder", got)
	}
	boards := []bdBoard{{ID: "ba", Cwd: "/code/a"}}
	if id := bdDockPick(boards, "", a.bdDockHere(s)); id != "" {
		t.Fatalf("dock beside B picks %q, want none", id)
	}
	cur = herdr.Pane{ID: "pa", WorkspaceID: "wa", Cwd: "/code/a"}
	if id := bdDockPick(boards, "", a.bdDockHere(s)); id != "ba" {
		t.Fatalf("dock back beside A picks %q, want ba", id)
	}
	host, cur = "mini", herdr.Pane{ID: "pr", WorkspaceID: "wr", Cwd: "/code/a"}
	if got := a.bdDockHere(s); got.host != "mini" || got.cwd != "" {
		t.Fatalf("dock beside a chat on another computer: %+v", got)
	}
	hdcTestSelect = func(*App) *hdcSel { return nil }
	if got := a.bdDockHere(s); got != (bdHereAt{}) {
		t.Fatalf("no chat: %+v", got)
	}
}
