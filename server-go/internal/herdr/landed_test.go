package herdr

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// landed.test.ts's cases, against real repositories.

func landedGitT(t *testing.T, dir string, args ...string) {
	t.Helper()
	c := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false"}, args...)...)
	c.Dir = dir
	if out, err := c.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func landedState(t *testing.T, cwd string) *herdrLanded {
	t.Helper()
	return landedOf(context.Background(), landedGit, cwd)
}

func TestLandedOf(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	root := t.TempDir()
	remote, clone := filepath.Join(root, "remote.git"), filepath.Join(root, "clone")
	landedGitT(t, root, "init", "-q", "--bare", "-b", "main", remote)
	landedGitT(t, root, "clone", "-q", remote, clone)
	landedGitT(t, clone, "checkout", "-q", "-b", "main")
	os.WriteFile(filepath.Join(clone, "a.txt"), []byte("a\n"), 0o644)
	landedGitT(t, clone, "add", ".")
	landedGitT(t, clone, "commit", "-q", "-m", "one")
	landedGitT(t, clone, "push", "-q", "-u", "origin", "main")
	landedGitT(t, clone, "remote", "set-head", "origin", "main")

	if l := landedState(t, root); l != nil {
		t.Fatalf("outside a repository: %+v", l)
	}
	solo := filepath.Join(root, "solo")
	os.Mkdir(solo, 0o755)
	landedGitT(t, solo, "init", "-q")
	os.WriteFile(filepath.Join(solo, "x"), []byte("x"), 0o644)
	landedGitT(t, solo, "add", ".")
	landedGitT(t, solo, "commit", "-q", "-m", "x")
	if l := landedState(t, solo); l != nil {
		t.Fatalf("no remote: %+v", l)
	}

	if l := landedState(t, clone); l == nil || *l != (herdrLanded{state: "landed", branch: "main", base: "origin/main"}) {
		t.Fatalf("fresh clone: %+v", l)
	}
	wt := filepath.Join(root, "wt")
	landedGitT(t, clone, "worktree", "add", "-q", "-b", "feature", wt, "origin/main")
	os.WriteFile(filepath.Join(wt, "b.txt"), []byte("b\n"), 0o644)
	if l := landedState(t, wt); l == nil || l.state != "dirty" || l.changes != 1 || l.branch != "feature" {
		t.Fatalf("untracked file: %+v", l)
	}
	landedGitT(t, wt, "add", ".")
	landedGitT(t, wt, "commit", "-q", "-m", "b")
	os.WriteFile(filepath.Join(wt, "b.txt"), []byte("b\nc\n"), 0o644)
	landedGitT(t, wt, "commit", "-q", "-am", "c")
	if l := landedState(t, wt); l == nil || l.state != "ahead" || l.ahead != 2 || l.changes != 0 {
		t.Fatalf("two commits: %+v", l)
	}
	// Squashed onto main and pushed: none of its commits are in main, its changes are.
	landedGitT(t, clone, "merge", "-q", "--squash", "feature")
	landedGitT(t, clone, "commit", "-q", "-m", "feature (squashed)")
	landedGitT(t, clone, "push", "-q", "origin", "main")
	if l := landedState(t, wt); l == nil || l.state != "landed" || l.ahead != 0 {
		t.Fatalf("squash-merged: %+v", l)
	}
	os.WriteFile(filepath.Join(clone, "d.txt"), []byte("d\n"), 0o644)
	landedGitT(t, clone, "add", ".")
	landedGitT(t, clone, "commit", "-q", "-m", "d")
	if l := landedState(t, clone); l == nil || l.state != "ahead" || l.ahead != 1 {
		t.Fatalf("unpushed commit on main: %+v", l)
	}
}

func TestLandedCache(t *testing.T) {
	var mu sync.Mutex
	var calls []string
	var now int64
	c := &landedCache{
		nowMS: func() int64 { return now },
		run: func(_ context.Context, args []string, cwd string) (string, error) {
			mu.Lock()
			calls = append(calls, args[0]+" @"+cwd)
			mu.Unlock()
			switch {
			case args[0] == "rev-parse" && args[1] == "--abbrev-ref":
				return "main\n", nil
			case args[0] == "symbolic-ref":
				return "origin/main\n", nil
			case args[0] == "status":
				if cwd == "/a" {
					return " M x\n?? y\n", nil
				}
				return "", nil
			case args[0] == "rev-list":
				return "0\n", nil
			}
			return "", &runError{message: "unexpected " + strings.Join(args, " ")}
		},
	}
	out := c.forPanes(context.Background(), []paneCwd{{"p1", "/a"}, {"p2", "/a"}, {"p3", "/b"}, {"p4", ""}})
	b := jsonx.Marshal(out)
	want := `{"p1":{"state":"dirty","branch":"main","base":"origin/main","ahead":0,"changes":2},"p2":{"state":"dirty","branch":"main","base":"origin/main","ahead":0,"changes":2},"p3":{"state":"landed","branch":"main","base":"origin/main","ahead":0,"changes":0}}`
	if string(b) != want {
		t.Fatalf("got %s", b)
	}
	n := len(calls)
	now = 10_000
	c.forPanes(context.Background(), []paneCwd{{"p1", "/a"}})
	if len(calls) != n {
		t.Fatalf("asked again within the TTL")
	}
	now = 30_000
	c.forPanes(context.Background(), []paneCwd{{"p1", "/a"}})
	if len(calls) == n {
		t.Fatalf("didn't ask again after the TTL")
	}
}
