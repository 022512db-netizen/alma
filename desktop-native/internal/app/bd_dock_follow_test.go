package app

import "testing"

// TestBdDockFollowsItsChat: the dock beside a chat shows the board picked
// there before, else the board of that chat's project, and an Alma
// project and a herdr workspace of the same name keep their own (Discord:
// Sloan — every Alma project shared one board).
func TestBdDockFollowsItsChat(t *testing.T) {
	boards := []bdBoard{
		{ID: "a", Name: "app", Cwd: "/code/app"},
		{ID: "b", Name: "site", Cwd: "/code/site/"},
		{ID: "h", Name: "herdr app", Workspace: "app"},
	}
	app := bdHereAt{ws: "app", cwd: "/code/app"}
	site := bdHereAt{ws: "site", cwd: "/code/site"}
	if got := bdDockPick(boards, "", site); got != "b" {
		t.Errorf("site project: %q, want b (its folder)", got)
	}
	if got := bdDockPick(boards, "", app); got != "h" {
		t.Errorf("app project: %q, want h (by workspace name first)", got)
	}
	if got := bdDockPick(boards, "a", app); got != "a" {
		t.Errorf("app project with a picked there: %q, want a", got)
	}
	if got := bdDockPick(boards, "deleted", site); got != "b" {
		t.Errorf("a remembered board since deleted: %q, want b", got)
	}
	if got := bdDockPick(boards, "", bdHereAt{cwd: "/elsewhere"}); got != "" {
		t.Errorf("no board there: %q, want \"\" (none)", got)
	}
	if bdDockScope(false, app) == bdDockScope(true, app) {
		t.Error("an Alma chat and a herdr chat of the same project share the dock's board")
	}
	if bdDockScope(false, app) == bdDockScope(false, site) {
		t.Error("two Alma projects share the dock's board")
	}
	if got, want := bdDockScope(false, bdHereAt{cwd: "/code/site/"}), bdDockScope(false, bdHereAt{cwd: "/code/site"}); got != want {
		t.Errorf("trailing slash: %q != %q", got, want)
	}
}

// TestBdDockFollowWorkspaces: the dock moves with its chat from workspace A
// to B and back. B without a board shows none, never A's board kept from
// before (X: @JonahFu); a board picked in B is remembered for B; a board
// made for B is B's at once.
func TestBdDockFollowWorkspaces(t *testing.T) {
	st := &bdState{probed: true, boards: []bdBoard{{ID: "ba", Name: "A", Workspace: "A"}}}
	picked := map[string]string{}
	recall := func(scope string) string { return picked[scope] }
	a := bdHereAt{ws: "A", cwd: "/code/a"}
	b := bdHereAt{ws: "B", cwd: "/code/b"}
	follow := func(what string, h bdHereAt, wantID string, wantNone bool) {
		t.Helper()
		id := st.dockFollow(true, h, recall)
		if id != "" {
			st.boardID = id // as bdSelectOf
		}
		if id != wantID || st.dockNone != wantNone {
			t.Fatalf("%s: board %q none %v, want %q none %v", what, id, st.dockNone, wantID, wantNone)
		}
	}
	follow("A", a, "ba", false)
	follow("A again", a, "", false)
	follow("B, no board", b, "", true)
	if st.boardID != "ba" {
		t.Fatalf("the board page's board changed to %q", st.boardID)
	}
	follow("back to A", a, "ba", false)
	if st.dockNone {
		t.Fatal("A's board hidden on the way back")
	}

	// A board picked in B's switcher is B's from then on, A keeps its own.
	picked[bdDockScope(true, b)] = "ba"
	follow("B, A's board picked there", b, "ba", false)
	delete(picked, bdDockScope(true, b))

	// B gets a board of its own.
	st.boards = append(st.boards, bdBoard{ID: "bb", Name: "B", Workspace: "B"})
	follow("B with its board", b, "bb", false)
	follow("A after B", a, "ba", false)

	// B's board is deleted: none again, not A's.
	st.boards = st.boards[:1]
	follow("B, its board deleted", b, "", true)

	// An Alma chat without a project shows none too.
	follow("Alma chat, no project", bdHereAt{}, "", true)
}
