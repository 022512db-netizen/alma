package herdr

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func settledRefs(t *testing.T) {
	t.Helper()
	prev := refsNow
	refsNow = func() time.Time { return time.Now().Add(time.Hour) }
	t.Cleanup(func() { refsNow = prev })
}

// readGitCommits says what git does, or nothing.
func TestReadGitCommits(t *testing.T) {
	root, _, clone := landedRepos(t)
	settledRefs(t)
	git := func(cwd string, args ...string) string {
		out, err := landedGit(context.Background(), args, cwd)
		if err != nil {
			return ""
		}
		return strings.TrimSpace(out)
	}
	check := func(step, cwd string, tells bool) gitCommits {
		t.Helper()
		g := readGitCommits(cwd)
		if (g.names != "") != tells {
			t.Fatalf("%s: %+v", step, g)
		}
		if !tells {
			return g
		}
		branch := git(cwd, "rev-parse", "--abbrev-ref", "HEAD")
		if branch == "HEAD" {
			branch = ""
		}
		base := landedBase(context.Background(), landedGit, cwd)
		if f := strings.Split(g.names, " "); f[0] != branch || f[1] != base {
			t.Fatalf("%s: names %q, git says %q %q", step, g.names, branch, base)
		}
		if head := git(cwd, "rev-parse", "HEAD"); g.head != head {
			t.Fatalf("%s: head %q, git says %q", step, g.head, head)
		}
		if at := git(cwd, "rev-parse", base); g.base != at {
			t.Fatalf("%s: base %q, git says %q", step, g.base, at)
		}
		return g
	}
	first := check("loose", clone, true)
	landedGitT(t, clone, "pack-refs", "--all")
	if g := check("packed", clone, true); g != first {
		t.Fatalf("packed: %+v, loose %+v", g, first)
	}
	landedGitT(t, clone, "commit", "-q", "--allow-empty", "-m", "two")
	check("loose over packed", clone, true)
	wt := filepath.Join(root, "wt")
	landedGitT(t, clone, "worktree", "add", "-q", "-b", "deep/feature", wt)
	os.Mkdir(filepath.Join(wt, "sub"), 0o755)
	check("worktree", filepath.Join(wt, "sub"), true)
	landedGitT(t, wt, "checkout", "-q", "--detach")
	check("detached", wt, true)
	landedGitT(t, clone, "remote", "set-head", "origin", "-d")
	check("no origin/HEAD", clone, true)
	landedGitT(t, clone, "pack-refs", "--all")
	check("no origin/HEAD, packed", clone, true)

	before := check("no replace", clone, true)
	landedGitT(t, clone, "replace", "HEAD", "HEAD~1")
	if g := check("replace", clone, true); g.extra == before.extra {
		t.Fatal("a replaced commit went unseen")
	}
	landedGitT(t, clone, "replace", "-d", "HEAD")

	// A tag named as the branch: git calls the branch heads/main.
	landedGitT(t, clone, "tag", "main")
	check("tag of the same name", clone, false)
	landedGitT(t, clone, "pack-refs", "--all")
	check("tag of the same name, packed", clone, false)
	landedGitT(t, clone, "tag", "-d", "main")
	check("tag gone", clone, true)

	check("no repository", root, false)
	fresh := filepath.Join(root, "fresh")
	landedGitT(t, root, "init", "-q", fresh)
	check("no commits, no remote", fresh, false)
}

// After a push to main the worktrees that had landed cost one git run
// between them, and every answer is landedOf's.
func TestLandedMainMoves(t *testing.T) {
	root, remote, clone := landedRepos(t)
	settledRefs(t)
	g := &countedGit{}
	var now int64
	c := &landedCache{run: g.run, nowMS: func() int64 { return now }}
	c.quiet.open = func(string) (treeWatch, error) { return &fakeWatch{}, nil }
	c.quiet.now = func() time.Time { return time.UnixMilli(now) }

	var cwds []string
	for i := range 6 {
		wt := filepath.Join(root, fmt.Sprint("wt", i))
		landedGitT(t, clone, "worktree", "add", "-q", "-b", fmt.Sprint("b", i), wt, "origin/main")
		cwds = append(cwds, wt)
	}
	ahead := cwds[5]
	os.WriteFile(filepath.Join(ahead, "new.txt"), []byte("not in main\n"), 0o644)
	landedGitT(t, ahead, "add", ".")
	landedGitT(t, ahead, "commit", "-q", "-m", "ahead")

	other := filepath.Join(root, "other")
	landedGitT(t, root, "clone", "-q", remote, other)
	push := func(name string, args ...string) {
		os.WriteFile(filepath.Join(other, name), []byte(name+"\n"), 0o644)
		landedGitT(t, other, "add", ".")
		landedGitT(t, other, append([]string{"commit", "-q", "-m", name}, args...)...)
		landedGitT(t, other, "push", "-q", "-f", "origin", "main")
		landedGitT(t, clone, "fetch", "-q")
	}
	var panes []paneCwd
	for i, cwd := range cwds {
		panes = append(panes, paneCwd{fmt.Sprint(i), cwd})
	}
	ask := func(step string) []string {
		t.Helper()
		now += landedTTL
		got := c.forPanes(context.Background(), panes)
		calls := g.take()
		for i, cwd := range cwds {
			want := landedOf(context.Background(), landedGit, cwd)
			o, _ := got.Val(fmt.Sprint(i)).(interface{ Val(string) any })
			if want == nil || o == nil || o.Val("state") != want.state || o.Val("ahead") != float64(want.ahead) || o.Val("branch") != want.branch {
				t.Fatalf("%s: %s: got %v, landedOf %+v", step, cwd, got.Val(fmt.Sprint(i)), want)
			}
		}
		return calls
	}
	ask("first")
	if calls := ask("still"); len(calls) != 0 {
		t.Fatalf("still: ran %q", calls)
	}
	push("p1")
	calls := ask("main moved")
	mb := 0
	for _, s := range calls {
		switch {
		case strings.HasPrefix(s, "merge-base --is-ancestor"):
			mb++
		case strings.HasPrefix(s, "rev-parse --abbrev-ref"), strings.HasPrefix(s, "symbolic-ref"), strings.HasPrefix(s, "status"):
			t.Fatalf("main moved: ran %q", calls)
		}
	}
	if lists := len(slices.DeleteFunc(slices.Clone(calls), func(s string) bool { return !strings.HasPrefix(s, "rev-list") })); mb != 1 || lists != 1 {
		t.Fatalf("main moved: ran %q", calls)
	}
	if calls := ask("still again"); len(calls) != 0 {
		t.Fatalf("still again: ran %q", calls)
	}

	// The branch lands by a squash; then main is rewritten without it.
	os.WriteFile(filepath.Join(other, "new.txt"), []byte("not in main\n"), 0o644)
	push("p2")
	if ask("squashed"); landedOf(context.Background(), landedGit, ahead).state != "landed" {
		t.Fatal("not landed")
	}
	push("p3")
	if calls := ask("moved on"); len(calls) != 1 {
		t.Fatalf("moved on: ran %q", calls)
	}
	landedGitT(t, other, "reset", "-q", "--hard", "HEAD~2")
	push("p4")
	ask("main rewritten")
	if l := landedOf(context.Background(), landedGit, ahead); l.state != "ahead" {
		t.Fatalf("rewritten: %+v", l)
	}
}

// Answers that grew old together are asked for again one a minute, and
// served meanwhile.
func TestAskAgain(t *testing.T) {
	_, _, clone := landedRepos(t)
	settledRefs(t)
	g := &countedGit{}
	var now int64
	c := &landedCache{run: g.run, nowMS: func() int64 { return now }}
	c.quiet.open = func(string) (treeWatch, error) { return &fakeWatch{}, nil }
	c.quiet.now = func() time.Time { return time.UnixMilli(now) }
	cwds := []string{clone}
	for i := range 4 {
		wt := filepath.Join(filepath.Dir(clone), fmt.Sprint("wt", i))
		landedGitT(t, clone, "worktree", "add", "-q", "-b", fmt.Sprint("b", i), wt, "origin/main")
		cwds = append(cwds, wt)
	}
	ask := func() (refs, status int) {
		for _, cwd := range cwds {
			if l := c.forFolder(context.Background(), cwd); l == nil || l.state != "landed" {
				t.Fatalf("%s: %+v", cwd, l)
			}
		}
		for _, s := range g.take() {
			switch {
			case strings.HasPrefix(s, "rev-parse --abbrev-ref"):
				refs++
			case strings.HasPrefix(s, "status"):
				status++
			}
		}
		return
	}
	if r, s := ask(); r != 5 || s != 5 {
		t.Fatal("first", r, s)
	}
	now += 10 * time.Hour.Milliseconds()
	for i := range 5 {
		if r, s := ask(); r != 1 || s != 1 {
			t.Fatal("turn", i, r, s)
		}
		now += landedTTL
		if r, s := ask(); r != 0 || s != 0 {
			t.Fatal("too soon", i, r, s)
		}
		now += askAgainEvery
	}
	if r, s := ask(); r != 0 || s != 0 {
		t.Fatal("all asked again", r, s)
	}
}

// gh is asked less often about a branch at rest that had no PR, and at the
// old pace once somebody commits or pushes.
func TestPRNoneAtRest(t *testing.T) {
	_, _, clone := landedRepos(t)
	landedGitT(t, clone, "checkout", "-q", "-b", "deep/feature")
	now := time.Now().Add(2 * time.Hour).UnixMilli()
	gh := 0
	c := &prCache{nowMS: func() int64 { return now }, run: func(ctx context.Context, cmd string, args []string, cwd string) (string, error) {
		if cmd == "gh" {
			gh++
			return "", &runError{message: "exit 1", stderr: "no pull requests found"}
		}
		return execRun(ctx, cmd, args, cwd)
	}}
	ask := func(step string, want int) {
		t.Helper()
		gh = 0
		if pr := c.forFolder(context.Background(), clone); pr != nil {
			t.Fatalf("%s: %+v", step, pr)
		}
		if gh != want {
			t.Fatalf("%s: gh ran %d times", step, gh)
		}
	}
	ask("first", 1)
	now += 3 * 60_000
	ask("at rest", 0)
	now += prNoneTTL
	ask("at rest, later", 1)
	at := time.UnixMilli(now)
	os.Chtimes(filepath.Join(clone, ".git", "refs", "heads", "deep", "feature"), at, at)
	now += 3 * 60_000
	ask("committed", 1)
	now += 3 * 60_000
	ask("soon after", 1)
}

// A folder git has no answer for is told from its files, without git.
func TestNoBase(t *testing.T) {
	root, _, clone := landedRepos(t)
	settledRefs(t)
	g := &countedGit{}
	var now int64
	c := &landedCache{run: g.run, nowMS: func() int64 { return now }}
	c.quiet.off = true
	check := func(step, cwd string, none bool) {
		t.Helper()
		if want := landedOf(context.Background(), landedGit, cwd) == nil; want != none {
			t.Fatalf("%s: git answers none: %v", step, want)
		}
		if got := noBase(cwd); got != none {
			t.Fatalf("%s: noBase %v", step, got)
		}
		now += landedTTL
		got, calls := c.forFolder(context.Background(), cwd), g.take()
		if (got == nil) != none || (none && len(calls) != 0) {
			t.Fatalf("%s: %+v, ran %q", step, got, calls)
		}
	}
	check("clone", clone, false)
	plain := filepath.Join(root, "plain")
	os.Mkdir(plain, 0o755)
	check("a plain folder", plain, true)
	if !noRepository(plain) || noRepository(clone) || noRepository(filepath.Join(root, "remote.git", "refs")) || noRepository(filepath.Join(root, "gone")) {
		t.Fatal("noRepository")
	}
	link := filepath.Join(root, "link")
	if err := os.Symlink(filepath.Join(clone, "sub"), link); err == nil {
		os.Mkdir(filepath.Join(clone, "sub"), 0o755)
		check("a link into the clone", link, false)
	}
	landedGitT(t, plain, "init", "-q", "-b", "main")
	landedGitT(t, plain, "commit", "-q", "--allow-empty", "-m", "one")
	check("no remote", plain, true)
	landedGitT(t, plain, "remote", "add", "origin", filepath.Join(root, "remote.git"))
	check("nothing fetched", plain, true)
	landedGitT(t, plain, "fetch", "-q")
	check("fetched", plain, false)
	landedGitT(t, plain, "remote", "set-head", "origin", "-d")
	landedGitT(t, plain, "pack-refs", "--all")
	check("packed", plain, false)
	landedGitT(t, plain, "remote", "remove", "origin")
	check("remote gone", plain, true)
}
