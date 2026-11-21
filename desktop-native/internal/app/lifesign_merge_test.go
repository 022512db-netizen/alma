package app

import "testing"

// Lifesign (2026-11-21): the Changes tab listed one row per tool call and
// the reply's outputs named a written-then-edited file twice.

func TestArtDiffGroupOneRowAFile(t *testing.T) {
	prev := "old"
	chs := []artDiffChange{
		{Type: "edit", FilePath: "/w/index.html"},
		{Type: "write", FilePath: "/w/scope.html"},
		{Type: "edit", FilePath: "/w/index.html"},
		{Type: "write", FilePath: "/w/plan.md"},
		{Type: "edit", FilePath: "/w/plan.md"},
		{Type: "edit", FilePath: "/w/index.html"},
		{Type: "write", FilePath: "/w/scope.html", PreviousContent: &prev},
	}
	fs := artDiffGroup(chs)
	if len(fs) != 3 {
		t.Fatalf("got %d rows, want 3", len(fs))
	}
	want := []struct{ path, kinds string }{
		{"/w/index.html", "edit ×3"},
		{"/w/scope.html", "write + rewrite"},
		{"/w/plan.md", "write + edit"},
	}
	for i, w := range want {
		if fs[i].path != w.path || artDiffKinds(&fs[i]) != w.kinds {
			t.Errorf("row %d = %s %q, want %s %q", i, fs[i].path, artDiffKinds(&fs[i]), w.path, w.kinds)
		}
	}
}

func TestW5ResListOneCardAFile(t *testing.T) {
	rs := []msgResource{
		{path: "/w/notes/plan.md", derived: true},
		{path: "notes/plan.md", derived: true},
		{path: "./notes/plan.md"},
		{path: "/w/notes//plan.md"},
		{path: "/w/index.html"},
		{path: "rel.txt", derived: true},
	}
	got := w5ResList(rs, "/w")
	var paths []string
	for _, r := range got {
		paths = append(paths, r.path)
	}
	if len(got) != 3 || got[0].path != "/w/notes/plan.md" || got[1].path != "/w/index.html" || got[2].path != "/w/rel.txt" {
		t.Fatalf("cards = %q", paths)
	}
	if n := len(w5ResList(rs[1:2], "")); n != 0 {
		t.Fatalf("a relative derived path without a workspace gave %d cards", n)
	}
}
