//go:build e2e

package app

// A herdr chat whose agent made a git worktree and went on there: the dock
// (Files, Changes, Commit, Terminal) is on the worktree, not on the folder
// the pane was started in (hd_workdir.go).

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestE2EHdDockFollowsWorktree(t *testing.T) {
	if os.Getenv("ALMA_E2E_URL") == "" {
		t.Skip("ALMA_E2E_URL not set")
	}
	repo, err := filepath.EvalSymlinks(artSeedRepo(t))
	if err != nil {
		t.Fatal(err)
	}
	root, err := os.MkdirTemp("", "alma-e2e-follow-")
	if err != nil {
		t.Fatal(err)
	}
	root, _ = filepath.EvalSymlinks(root)
	t.Cleanup(func() { os.RemoveAll(root) })
	wt := filepath.Join(root, "fix-greeting")
	// What the agent ran: the worktree is there when the chat is read.
	hdArtSh(t, repo, "git worktree add -q -b fix-greeting "+wt)
	if err := os.WriteFile(filepath.Join(wt, "worktree-note.txt"), []byte("made in the worktree\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	bash := map[string]any{"id": "b1", "kind": "tool", "time": "2026-11-28T09:00:20Z", "tool": map[string]any{
		"id": "b1", "name": "Bash", "summary": "git worktree add", "done": true, "result": "Preparing worktree",
		"input": map[string]any{"command": "git worktree add -b fix-greeting " + wt + " && cd " + wt}}}
	hdcE2EFixture = func(fx *hdcFixture) {
		hdArtChat(fx, "p2", repo, "main", []any{
			map[string]any{"id": "u1", "kind": "user", "text": "Fix the greeting in a worktree of its own.", "time": "2026-11-28T09:00:00Z"},
			bash,
			hdArtTool("t1", "Write", map[string]any{"file_path": filepath.Join(wt, "worktree-note.txt"), "content": "made in the worktree\n"}),
			map[string]any{"id": "a1", "kind": "assistant", "text": "Done in `fix-greeting`.", "time": "2026-11-28T09:01:00Z"},
		})
	}
	hdcE2ESnapshot = func(s string) string { return hdArtSnapshot(s, map[string]string{"p2": repo}) }
	hdcE2EDock = true
	t.Cleanup(func() { hdcE2EFixture, hdcE2ESnapshot, hdcE2EDock = nil, nil, false })

	e := hdcE2ESetup(t, false)
	a, tt := e.a, e.tt
	e.cur = "p2"
	tt.Frame()
	e.until(t, "p2's transcript", func() bool { return tt.HasText("Fix the greeting in a worktree of its own.") })
	e.until(t, "the dock's rail", func() bool { return tt.HasText("Files") })
	if err := tt.Click("Files"); err != nil {
		t.Fatalf("%v; texts: %s", err, strings.Join(tt.Texts(), " | "))
	}
	s := a.artS()
	e.p.until(t, "the dock on the worktree", 20*time.Second, tt, func() bool {
		return s.open && !s.binding && s.threadID == "hd:local:p2" && s.wsPath == wt
	})
	if s.hdCwd != wt {
		t.Fatalf("the dock's folder is %q, want %q", s.hdCwd, wt)
	}
	a.artSetTab(artTabFiles)
	for end := time.Now().Add(15 * time.Second); !tt.HasText("worktree-note.txt"); {
		if time.Now().After(end) {
			shot(t, tt, "hd-follow-files-missing")
			t.Fatalf("the worktree's files are not shown (ws %q, tab %q): %s", s.wsPath, s.tab, strings.Join(tt.Texts(), " | "))
		}
		e.idle(200 * time.Millisecond)
	}
	tt.Move(640, 5)
	e.idle(800 * time.Millisecond)
	shot(t, tt, "hd-follow-files")
	a.artSetTab(artTabCommit)
	e.p.until(t, "the worktree's git status", 20*time.Second, tt, func() bool {
		g := s.gitp.status
		return s.gitp.ws == s.wsID && g != nil && g.Branch != nil && *g.Branch == "fix-greeting" && !tt.HasText("Loading git status...") && tt.HasText("worktree-note.txt")
	})
	e.idle(800 * time.Millisecond)
	shot(t, tt, "hd-follow-commit")

	// The worktree removed when the work is done: back on the pane's folder.
	hdArtSh(t, repo, "git worktree remove --force "+wt)
	s.bindTried = time.Time{}
	a.artHdBind("hd:local:p2")
	e.p.until(t, "the dock back on the repo", 20*time.Second, tt, func() bool {
		return !s.binding && s.wsPath == repo && s.hdErr == ""
	})
}
