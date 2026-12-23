package herdr

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// countedGit is landedGit, keeping what it ran.
type countedGit struct {
	mu    sync.Mutex
	calls []string
}

func (g *countedGit) run(ctx context.Context, args []string, cwd string) (string, error) {
	g.mu.Lock()
	g.calls = append(g.calls, strings.Join(args, " "))
	g.mu.Unlock()
	return landedGit(ctx, args, cwd)
}

func (g *countedGit) take() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	c := g.calls
	g.calls = nil
	return c
}

func landedRepos(t *testing.T) (root, remote, clone string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	root, _ = filepath.EvalSymlinks(t.TempDir())
	remote, clone = filepath.Join(root, "remote.git"), filepath.Join(root, "clone")
	landedGitT(t, root, "init", "-q", "--bare", "-b", "main", remote)
	landedGitT(t, root, "clone", "-q", remote, clone)
	landedGitT(t, clone, "checkout", "-q", "-b", "main")
	os.WriteFile(filepath.Join(clone, "a.txt"), []byte("a\n"), 0o644)
	landedGitT(t, clone, "add", ".")
	landedGitT(t, clone, "commit", "-q", "-m", "one")
	landedGitT(t, clone, "push", "-q", "-u", "origin", "main")
	landedGitT(t, clone, "remote", "set-head", "origin", "main")
	return root, remote, clone
}

// A folder whose refs stand as they were runs git status alone, and answers
// as landedOf does at every step.
func TestLandedKeepsRefs(t *testing.T) {
	root, _, clone := landedRepos(t)
	prevNow := refsNow
	refsNow = func() time.Time { return time.Now().Add(time.Hour) }
	t.Cleanup(func() { refsNow = prevNow })

	g := &countedGit{}
	var now int64
	c := &landedCache{run: g.run, nowMS: func() int64 { return now }}
	c.quiet.off = true // landed_quiet_test.go
	ask := func(step, cwd string, onlyStatus bool) *herdrLanded {
		t.Helper()
		now += landedTTL
		got := c.forFolder(context.Background(), cwd)
		calls := g.take()
		want := landedOf(context.Background(), landedGit, cwd)
		if (got == nil) != (want == nil) || (got != nil && *got != *want) {
			t.Fatalf("%s: got %+v, landedOf %+v", step, got, want)
		}
		if only := len(calls) == 1 && calls[0] == "status --porcelain"; only != onlyStatus {
			t.Fatalf("%s: ran %q", step, calls)
		}
		return got
	}

	ask("first", clone, false)
	ask("again", clone, true)
	ask("again", clone, true)
	os.WriteFile(filepath.Join(clone, "b.txt"), []byte("b\n"), 0o644)
	if l := ask("untracked file", clone, true); l.state != "dirty" {
		t.Fatalf("untracked: %+v", l)
	}
	landedGitT(t, clone, "add", ".")
	landedGitT(t, clone, "commit", "-q", "-m", "b")
	if l := ask("commit", clone, false); l.state != "ahead" || l.ahead != 1 {
		t.Fatalf("commit: %+v", l)
	}
	ask("again", clone, true)
	landedGitT(t, clone, "push", "-q", "origin", "main")
	if l := ask("pushed", clone, false); l.state != "landed" {
		t.Fatalf("pushed: %+v", l)
	}
	ask("again", clone, true)
	landedGitT(t, clone, "pack-refs", "--all")
	ask("packed", clone, true)
	ask("again", clone, true)

	// A worktree (.git is a file) and a folder within it.
	wt := filepath.Join(root, "wt")
	landedGitT(t, clone, "worktree", "add", "-q", "-b", "feature", wt, "origin/main")
	sub := filepath.Join(wt, "sub")
	os.Mkdir(sub, 0o755)
	ask("worktree", wt, false)
	ask("again", wt, true)
	ask("subfolder", sub, false)
	ask("again", sub, true)
	os.WriteFile(filepath.Join(sub, "c.txt"), []byte("c\n"), 0o644)
	landedGitT(t, wt, "add", ".")
	landedGitT(t, wt, "commit", "-q", "-m", "c")
	if l := ask("worktree commit", sub, false); l.state != "ahead" || l.branch != "feature" {
		t.Fatalf("worktree commit: %+v", l)
	}
	landedGitT(t, wt, "checkout", "-q", "--detach")
	if l := ask("detached", wt, false); l.branch != "" {
		t.Fatalf("detached: %+v", l)
	}
	ask("again", wt, true)
	landedGitT(t, clone, "remote", "set-head", "origin", "-d")
	ask("no origin/HEAD", clone, false)
	ask("again", clone, true)

	// Not a repository: asked every time, nothing kept.
	ask("outside", root, false)
	ask("outside again", root, false)

	// Refs written within refsRacy aren't trusted.
	before := time.Now() // stopped here: a loaded machine takes seconds over a commit
	refsNow = func() time.Time { return before }
	landedGitT(t, clone, "commit", "-q", "--allow-empty", "-m", "e")
	ask("fresh refs", clone, false)
	ask("fresh refs again", clone, false)

	// After refsMaxAge git is asked all the same.
	refsNow = func() time.Time { return time.Now().Add(time.Hour) }
	ask("settled", clone, false)
	ask("again", clone, true)
	now += refsMaxAge
	ask("old", clone, false)
}

// The PR lookup's branch stands while the refs do.
func TestPRBranchKeepsRefs(t *testing.T) {
	_, _, clone := landedRepos(t)
	prevNow := refsNow
	refsNow = func() time.Time { return time.Now().Add(time.Hour) }
	t.Cleanup(func() { refsNow = prevNow })

	var mu sync.Mutex
	var calls []string
	c := &prCache{run: func(ctx context.Context, cmd string, args []string, cwd string) (string, error) {
		mu.Lock()
		calls = append(calls, cmd+" "+strings.Join(args, " "))
		mu.Unlock()
		return execRun(ctx, cmd, args, cwd)
	}}
	c.init()
	ask := func(step, want string, git bool) {
		t.Helper()
		calls = nil
		if got := c.branchOf(context.Background(), clone); got != want {
			t.Fatalf("%s: branch %q, want %q", step, got, want)
		}
		if (len(calls) > 0) != git {
			t.Fatalf("%s: ran %q", step, calls)
		}
	}
	ask("main", "", true)
	ask("again", "", false)
	landedGitT(t, clone, "checkout", "-q", "-b", "feature")
	ask("feature", "feature", true)
	ask("again", "feature", false)
	landedGitT(t, clone, "remote", "set-head", "origin", "-d")
	ask("no origin/HEAD", "feature", true)
	landedGitT(t, clone, "checkout", "-q", "main")
	ask("back on main", "", true)
	ask("again", "", false)
}

func TestFindGitDir(t *testing.T) {
	root, _, clone := landedRepos(t)
	g, common, ok := findGitDir(filepath.Join(clone, "x", "y"))
	if !ok || g != filepath.Join(clone, ".git") || common != g {
		t.Fatalf("clone: %q %q %v", g, common, ok)
	}
	if _, _, ok := findGitDir("relative"); ok {
		t.Fatal("relative folder")
	}
	wt := filepath.Join(root, "wt")
	landedGitT(t, clone, "worktree", "add", "-q", "-b", "f", wt)
	g, common, ok = findGitDir(wt)
	if !ok || !strings.HasPrefix(g, filepath.Join(clone, ".git", "worktrees")) || common != filepath.Join(clone, ".git") {
		t.Fatalf("worktree: %q %q %v", g, common, ok)
	}
	t.Setenv("GIT_DIR", filepath.Join(clone, ".git"))
	if _, _, ok := findGitDir(clone); ok {
		t.Fatal("GIT_DIR set")
	}
}
