package herdr

import (
	"strings"
	"testing"
)

func TestNestWorktrees(t *testing.T) {
	w := func(id, folder, of string) Workspace { return Workspace{ID: id, Folder: folder, WorktreeOf: of} }
	order := func(in []Workspace, apart func(Workspace) bool) string {
		var out []string
		for _, x := range NestWorktrees(in, apart) {
			if x.Nested {
				x.ID = ">" + x.ID
			}
			out = append(out, x.ID)
		}
		return strings.Join(out, " ")
	}
	// The worktrees follow their own, in their order; the group stands
	// where its first one stood. One whose repository isn't open stays.
	in := []Workspace{w("fix", "/wt/fix", "/code/alma"), w("docs", "/code/docs", ""), w("alma", "/code/alma/", ""),
		w("lost", "/wt/lost", "/code/gone"), w("feat", "/wt/feat", "/code/alma")}
	if got := order(in, nil); got != "alma >fix >feat docs lost" {
		t.Error(got)
	}
	// A pinned one keeps its place, and so does a pinned repository's.
	if got := order(in, func(x Workspace) bool { return x.ID == "fix" }); got != "fix docs alma >feat lost" {
		t.Error(got)
	}
	if got := order(in, func(x Workspace) bool { return x.ID == "alma" }); got != "fix docs alma lost feat" {
		t.Error(got)
	}
	// The same path on another machine is another repository.
	far := w("far", "/wt/far", "/code/alma")
	far.Machine = "box"
	if got := order([]Workspace{far, w("alma", "/code/alma", "")}, nil); got != "far alma" {
		t.Error(got)
	}
	// Windows spells a folder either way.
	if got := order([]Workspace{w("wt", `C:\wt\x`, "C:/code/alma"), w("alma", `c:\code\alma`, "")}, nil); got != "alma >wt" {
		t.Error(got)
	}
}
