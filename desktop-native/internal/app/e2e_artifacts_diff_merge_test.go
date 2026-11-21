//go:build e2e

package app

import (
	"encoding/json"
	"testing"
	"time"
)

// Lifesign (2026-11-21): "6 changes" listed index.html three times and the
// Markdown file twice. One row a file, its counts summed; expanding it
// shows each change.
func TestE2EArtifactsDiffMerged(t *testing.T) {
	e := artE2ESetup(t, false)
	a, tt := e.a, e.tt
	s := a.artS()
	e.wait(t, "workspace bound", func() bool { return a.artReady() })
	a.artSetTab(artTabDiff)
	a.artSetOpen(true)
	e.settle(t, "changes loaded", func() bool { return s.diff.loaded && !s.diff.busy })
	md := "/w/docs/2026-11-21-mcp-query-profiles.md"
	chs := []artDiffChange{
		{Type: "edit", FilePath: "index.html", OldString: "<h1>A</h1>", NewString: "<h1>B</h1>\n<p>x</p>", ToolCallID: "e1"},
		{Type: "write", FilePath: "mcp-report-scope.html", Content: "<div>\n<p>scope</p>\n</div>\n", ToolCallID: "w1"},
		{Type: "edit", FilePath: "index.html", OldString: "<p>x</p>", NewString: "<p>y</p>", ToolCallID: "e2"},
		{Type: "write", FilePath: md, Content: "# Profiles\n\n- a\n- b\n", ToolCallID: "w2"},
		{Type: "edit", FilePath: md, OldString: "- b", NewString: "- b\n- c", ToolCallID: "e3"},
		{Type: "edit", FilePath: "index.html", OldString: "<h1>B</h1>", NewString: "<h1>C</h1>", ToolCallID: "e4"},
	}
	var raw []json.RawMessage
	for _, ch := range chs {
		b, _ := json.Marshal(ch)
		raw = append(raw, b)
	}
	s.fileWrites = raw
	e.idle(300 * time.Millisecond)
	if len(s.diff.files) != 3 {
		t.Fatalf("%d rows, want 3", len(s.diff.files))
	}
	for _, name := range []string{"index.html", "mcp-report-scope.html", "2026-11-21-mcp-query-profiles.md"} {
		// A row is its button and its text: count rows, not matches.
		rows := map[int]bool{}
		for _, r := range tt.FindAll(name) {
			rows[int(r.Y+r.H/2)/20] = true
		}
		if len(rows) != 1 {
			t.Fatalf("%s shown in %d rows: %v", name, len(rows), tt.FindAll(name))
		}
	}
	if n := artTabCount(s, artTabDiff); n != 3 {
		t.Fatalf("Changes badge %d, want 3", n)
	}
	if !tt.HasText("edit ×3") || !tt.HasText("write + edit") {
		t.Fatal("the rows' kinds are missing")
	}
	shot(t, tt, "art-diff-merged")
	if err := tt.Click("index.html"); err != nil {
		t.Fatal(err)
	}
	e.idle(400 * time.Millisecond)
	if !s.diff.expanded[(&artDiffFile{path: "index.html"}).key()] {
		t.Fatal("click did not expand the row")
	}
	shot(t, tt, "art-diff-merged-open")
}
