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
		t.Errorf("no board there: %q, want \"\" (stay)", got)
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
