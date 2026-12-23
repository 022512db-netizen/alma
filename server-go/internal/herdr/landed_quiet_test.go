package herdr

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type fakeWatch struct {
	seq    atomic.Uint64
	closed atomic.Bool
}

func (w *fakeWatch) Seq() uint64 { return w.seq.Load() }
func (w *fakeWatch) Close()      { w.closed.Store(true) }

// A still work tree isn't looked at again: git status runs when the tree,
// the index or HEAD's commit moved, or quietMaxAge passed, and not when only
// origin's branch did.
func TestLandedQuiet(t *testing.T) {
	_, _, clone := landedRepos(t)
	prevNow := refsNow
	refsNow = func() time.Time { return time.Now().Add(time.Hour) }
	t.Cleanup(func() { refsNow = prevNow })

	g := &countedGit{}
	var now int64
	w := &fakeWatch{}
	c := &landedCache{run: g.run, nowMS: func() int64 { return now }}
	c.quiet.open = func(top string) (treeWatch, error) {
		if top != clone {
			t.Errorf("watching %q", top)
		}
		return w, nil
	}
	c.quiet.now = func() time.Time { return time.UnixMilli(now) }
	ask := func(step string, status, other bool) *herdrLanded {
		t.Helper()
		now += landedTTL
		got := c.forFolder(context.Background(), clone)
		calls := g.take()
		if want := landedOf(context.Background(), landedGit, clone); got == nil || *got != *want {
			t.Fatalf("%s: got %+v, landedOf %+v", step, got, want)
		}
		ran := slices.Contains(calls, "status --porcelain")
		n := len(calls)
		if ran {
			n--
		}
		if ran != status || (n > 0) != other {
			t.Fatalf("%s: ran %q", step, calls)
		}
		return got
	}

	ask("first", true, true)
	ask("still", false, false)
	ask("still", false, false)
	os.WriteFile(filepath.Join(clone, "b.txt"), []byte("b\n"), 0o644)
	w.seq.Add(1)
	if l := ask("a file came", true, false); l.state != "dirty" || l.changes != 1 {
		t.Fatalf("a file came: %+v", l)
	}
	ask("still dirty", false, false)
	landedGitT(t, clone, "add", ".") // the index alone
	ask("staged", true, false)
	ask("still", false, false)
	landedGitT(t, clone, "commit", "-q", "-m", "b")
	if l := ask("committed", true, true); l.state != "ahead" {
		t.Fatalf("committed: %+v", l)
	}
	ask("still ahead", false, false)
	landedGitT(t, clone, "push", "-q", "origin", "main")
	if l := ask("pushed", false, true); l.state != "landed" {
		t.Fatalf("pushed: %+v", l)
	}
	landedGitT(t, clone, "checkout", "-q", "-b", "other")
	ask("another branch", true, true)
	os.WriteFile(filepath.Join(clone, ".git", "info", "exclude"), []byte("*.log\n"), 0o644)
	ask("ignores", true, false)
	now += quietMaxAge.Milliseconds()
	ask("old", true, true)
	ask("still", false, false)

	// Submodules' commits live in .git: git is asked each time.
	os.WriteFile(filepath.Join(clone, ".gitmodules"), nil, 0o644)
	ask("submodules", true, false)
	ask("submodules again", true, false)
	os.Remove(filepath.Join(clone, ".gitmodules"))
	w.seq.Add(1)
	ask("no submodules", true, false)

	// Files written within refsRacy aren't trusted.
	before := time.Now() // stopped here: a loaded machine takes seconds over a commit
	refsNow = func() time.Time { return before }
	landedGitT(t, clone, "commit", "-q", "--allow-empty", "-m", "e")
	ask("fresh", true, true)
	ask("fresh again", true, true)

	// The watch goes when nobody asks.
	c.quiet.sweepIdle()
	if w.closed.Load() {
		t.Fatal("closed while in use")
	}
	now += quietIdle.Milliseconds()
	c.quiet.sweepIdle()
	if w.closed.Load() {
		t.Fatal("closed over a still tree")
	}
	w.seq.Add(1)
	c.quiet.sweepIdle()
	if !w.closed.Load() || len(c.quiet.m) != 0 || c.quiet.sweep != nil {
		t.Fatalf("left watching: %v", c.quiet.m)
	}
}

// What changes while git status runs counts as after it.
func TestLandedQuietDuring(t *testing.T) {
	_, _, clone := landedRepos(t)
	prevNow := refsNow
	refsNow = func() time.Time { return time.Now().Add(time.Hour) }
	t.Cleanup(func() { refsNow = prevNow })
	w := &fakeWatch{}
	q := &landedQuiet{open: func(string) (treeWatch, error) { return w, nil }}
	runs := 0
	run := func(ctx context.Context, args []string, cwd string) (string, error) {
		runs++
		out, err := landedGit(ctx, args, cwd)
		if runs == 1 {
			os.WriteFile(filepath.Join(clone, "late.txt"), nil, 0o644)
			w.seq.Add(1)
		}
		return out, err
	}
	for i, want := range []int{0, 1, 1} {
		if n, _, ok := q.of(context.Background(), run, clone, clone); !ok || n != want {
			t.Fatalf("ask %d: %d changes, want %d", i, n, want)
		}
	}
	if runs != 2 {
		t.Fatalf("%d runs", runs)
	}
}

// With the system's own watch, every kind of change shows, as git has it.
func TestLandedQuietWatched(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("no cheap tree watch here")
	}
	root, _, clone := landedRepos(t)
	prevNow := refsNow
	refsNow = func() time.Time { return time.Now().Add(time.Hour) }
	t.Cleanup(func() { refsNow = prevNow })
	wt := filepath.Join(root, "wt")
	landedGitT(t, clone, "worktree", "add", "-q", "-b", "feature", wt, "origin/main")
	os.MkdirAll(filepath.Join(wt, "deep", "er"), 0o755)
	os.WriteFile(filepath.Join(wt, "deep", "er", "x.txt"), []byte("one\n"), 0o644)
	landedGitT(t, wt, "add", ".")
	landedGitT(t, wt, "commit", "-q", "-m", "deep")

	g := &countedGit{}
	var now atomic.Int64
	c := &landedCache{run: g.run, nowMS: now.Load}
	t.Cleanup(func() {
		for _, k := range c.quiet.m {
			k.watch.Close()
		}
	})
	ask := func(cwd string) (*herdrLanded, []string) {
		now.Add(landedTTL)
		l := c.forFolder(context.Background(), cwd)
		return l, g.take()
	}
	settle := func(step, cwd string) {
		t.Helper()
		want := landedOf(context.Background(), landedGit, cwd)
		var got *herdrLanded
		var calls []string
		quiet := 0
		for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
			if got, calls = ask(cwd); got != nil && *got == *want && len(calls) == 0 {
				if quiet++; quiet == 10 {
					return
				}
				continue
			}
			quiet = 0
		}
		t.Fatalf("%s: got %+v, git says %+v, ran %q", step, got, want, calls)
	}
	settle("worktree", wt)
	settle("clone", clone)
	x := filepath.Join(wt, "deep", "er", "x.txt")
	for _, s := range []struct {
		step string
		do   func() error
	}{
		{"edited in place", func() error { return os.WriteFile(x, []byte("two\n"), 0o644) }},
		{"put back", func() error { return os.WriteFile(x, []byte("one\n"), 0o644) }},
		{"new file at the top", func() error { return os.WriteFile(filepath.Join(wt, "n.txt"), nil, 0o644) }},
		{"moved", func() error { return os.Rename(filepath.Join(wt, "n.txt"), filepath.Join(wt, "deep", "n.txt")) }},
		{"removed", func() error { return os.Remove(filepath.Join(wt, "deep", "n.txt")) }},
		{"folder removed", func() error { return os.RemoveAll(filepath.Join(wt, "deep")) }},
		{"restored", func() error { landedGitT(t, wt, "checkout", "--", "."); return nil }},
		{"committed", func() error { landedGitT(t, wt, "commit", "-q", "--allow-empty", "-m", "z"); return nil }},
	} {
		if err := s.do(); err != nil {
			t.Fatal(err)
		}
		settle(s.step, wt)
	}
	// git's own files don't count as the work tree's.
	seq := c.quiet.m[clone].watch.Seq()
	os.WriteFile(filepath.Join(clone, ".git", "scratch"), nil, 0o644)
	time.Sleep(1500 * time.Millisecond)
	if got := c.quiet.m[clone].watch.Seq(); got != seq {
		t.Fatalf("a write in .git counted: %d → %d", seq, got)
	}
}

// ALMA_LANDED_PERF=dir,dir,... asks for each folder as the clients do, with
// and without the watch, and says what git cost.
func TestLandedQuietPerf(t *testing.T) {
	dirs := strings.Split(os.Getenv("ALMA_LANDED_PERF"), ",")
	if dirs[0] == "" {
		t.Skip("ALMA_LANDED_PERF not set")
	}
	every, err := time.ParseDuration(os.Getenv("ALMA_LANDED_PERF_EVERY"))
	if err != nil {
		every = 20 * time.Second
	}
	var panes []paneCwd
	for _, d := range dirs {
		panes = append(panes, paneCwd{pane: d, cwd: d})
	}
	for _, off := range []bool{true, false} {
		var now int64
		g := &countedGit{}
		c := &landedCache{run: g.run, nowMS: func() int64 { return now }}
		c.quiet.off = off
		for i := range 5 {
			if i > 0 {
				time.Sleep(every)
			}
			now += landedTTL
			own, kids := perfCPU()
			at := time.Now()
			c.forPanes(context.Background(), panes)
			wall := time.Since(at)
			own2, kids2 := perfCPU()
			t.Logf("watch=%v round %d: %d folders, %d git runs, git CPU %v, own CPU %v, wall %v", !off, i, len(dirs), len(g.take()), kids2-kids, own2-own, wall)
		}
	}
}
