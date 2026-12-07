package workspaces

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// TestDetectPR is detectAndPersistPRFromOutput in Go (G30): the thread's
// worktree gets the PR gh reports for the number in the output, gh run in
// the Bash call's cwd; a workspace that is no worktree, or already holds
// the number, is left as it is and gh is not run.
func TestDetectPR(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell-script gh")
	}
	db := turnProjectDB(t)
	ctx := context.Background()
	bin, cwd := t.TempDir(), t.TempDir()
	calls := filepath.Join(t.TempDir(), "calls")
	gh := "#!/bin/sh\necho \"$PWD $*\" >> '" + calls + "'\n" +
		`printf '{"number":42,"url":"https://github.com/o/r/pull/42","title":"T","state":"OPEN","baseRefName":"main","statusCheckRollup":[]}'` + "\n"
	if err := os.WriteFile(filepath.Join(bin, "gh"), []byte(gh), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	addWS(t, db, "wt", "Tree", cwd, 0, nil, nil)
	exec(`UPDATE workspaces SET is_worktree = 1, worktree_branch = 'feat' WHERE id = 'wt'`)
	addWS(t, db, "plain", "Plain", cwd, 0, nil, nil)
	addWS(t, db, "same", "Same", cwd, 0, nil, nil)
	exec(`UPDATE workspaces SET is_worktree = 1, worktree_branch = 'b', pr_number = 42 WHERE id = 'same'`)
	exec(`INSERT INTO chat_threads (id, workspace_id) VALUES ('t1', 'wt'), ('t2', 'plain'), ('t3', 'same'), ('t4', NULL)`)
	out := "Creating pull request\nhttps://github.com/o/r/pull/0042\n"

	for _, th := range []string{"t2", "t3", "t4", "nope", ""} {
		if !DetectPR(ctx, db, out, "", cwd, th) {
			t.Errorf("%q: left to Node", th)
		}
	}
	if !DetectPR(ctx, db, "no url", "", cwd, "t1") {
		t.Error("no url: left to Node")
	}
	if b, _ := os.ReadFile(calls); len(b) > 0 {
		t.Fatalf("gh ran: %s", b)
	}
	if !DetectPR(ctx, db, "", out, cwd, "t1") {
		t.Fatal("left to Node")
	}
	b, _ := os.ReadFile(calls)
	if got, _ := filepath.EvalSymlinks(cwd); !strings.HasSuffix(strings.TrimSpace(string(b)), " pr view 42 --json "+prFields) ||
		!(strings.HasPrefix(string(b), cwd+" ") || strings.HasPrefix(string(b), got+" ")) {
		t.Errorf("gh: %s", b)
	}
	var num int64
	var url, state, base, updated string
	if err := db.QueryRow(`SELECT pr_number, pr_url, pr_state, pr_base_branch, updated_at FROM workspaces WHERE id = 'wt'`).Scan(&num, &url, &state, &base, &updated); err != nil {
		t.Fatal(err)
	}
	if num != 42 || url != "https://github.com/o/r/pull/42" || state != "OPEN" || base != "main" || updated == "u" {
		t.Errorf("row: %d %s %s %s %s", num, url, state, base, updated)
	}
	if err := db.QueryRow(`SELECT updated_at FROM workspaces WHERE id = 'same'`).Scan(&updated); err != nil || updated != "u" {
		t.Errorf("same: %s %v", updated, err)
	}

	// What Go would not read as Node does is Node's.
	if DetectPR(ctx, db, "https://github.com/o/r/pull/12345678901234567", "", cwd, "t1") {
		t.Error("a number past 2^53")
	}
	if DetectPR(ctx, db, "https://github.com/o/r/pull/7", "", "rel", "t1") {
		t.Error("a relative cwd")
	}
}
