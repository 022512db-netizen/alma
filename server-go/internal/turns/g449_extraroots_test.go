package turns

import (
	"context"
	"database/sql"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

// G449: Bash writes into a project's additional folders without asking,
// as bash.ts passes additionalPathsForWorkspacePath(cwd) to the analysis;
// a worktree without its own folders has its project's.
func TestG449ExtraRoots(t *testing.T) {
	dir := t.TempDir()
	db, err := sql.Open("sqlite3", "file:"+filepath.Join(dir, "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if _, err := db.Exec(`CREATE TABLE workspaces (id TEXT PRIMARY KEY, path TEXT, additional_paths TEXT, is_worktree INTEGER, parent_workspace_id TEXT, created_at INTEGER, updated_at INTEGER)`); err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(dir, "main")
	other := filepath.Join(dir, "lib")
	wt := filepath.Join(dir, "wt")
	extra, _ := json.Marshal([]string{other, "", other})
	for _, r := range [][]any{
		{"p", root, string(extra), 0, nil},
		{"w", wt, nil, 1, "p"},
		{"b", filepath.Join(dir, "bad"), "{", 0, nil},
	} {
		if _, err := db.Exec(`INSERT INTO workspaces VALUES (?, ?, ?, ?, ?, 1, 1)`, r...); err != nil {
			t.Fatal(err)
		}
	}
	tr := &turn{r: &Runner{DB: func() *sql.DB { return db }}}
	ctx := context.Background()
	if got := tr.bashExtraRoots(ctx, root); len(got) != 1 || got[0] != other {
		t.Fatalf("project folders %v", got)
	}
	if got := tr.bashExtraRoots(ctx, wt); len(got) != 1 || got[0] != other {
		t.Fatalf("worktree folders %v", got)
	}
	for _, p := range []string{filepath.Join(dir, "bad"), filepath.Join(dir, "none"), ""} {
		if got := tr.bashExtraRoots(ctx, p); got != nil {
			t.Errorf("%q: %v", p, got)
		}
	}

	in := filepath.Join(other, "out.txt")
	cmd := "echo hi > " + in
	if bashSkipsGate(cmd, root, nil) {
		t.Fatal("outside write skipped without extra folders")
	}
	if !bashSkipsGate(cmd, root, []string{other}) {
		t.Error("write into an extra folder asks")
	}
	// relative targets still resolve against the working directory
	rel := "echo hi > ../lib/out.txt"
	if strings.Contains(root, "..") || bashSkipsGate(rel, root, []string{other}) != bashSkipsGate(rel, root, nil) {
		t.Error("relative target counted against an extra folder")
	}
	if bashSkipsGate("echo hi > "+filepath.Join(dir, "elsewhere", "x"), root, []string{other}) {
		t.Error("write outside every folder skipped")
	}
	// the card's basis keeps quickLocalAnalysis(command, cwd): no extra folders
	if _, ok := bashLocalAnalysis(cmd, root, []string{other}); !ok {
		t.Error("local analysis with extra folders")
	}
	if got := bashAnalysisBasis(bashAnalysis{}, cmd, root); got != "rule" {
		t.Errorf("basis %q", got)
	}
}
