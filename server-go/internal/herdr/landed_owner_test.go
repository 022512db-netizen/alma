package herdr

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// A branch squashed or rebased onto main, whose lines main has changed
// since, has landed; one with a change main never took has not.
func TestLandedAfterMainMovedOn(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	root := t.TempDir()
	remote, clone := filepath.Join(root, "remote.git"), filepath.Join(root, "clone")
	landedGitT(t, root, "init", "-q", "--bare", "-b", "main", remote)
	landedGitT(t, root, "clone", "-q", remote, clone)
	landedGitT(t, clone, "checkout", "-q", "-b", "main")
	write := func(dir, name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(clone, "a.txt", "first line here\nsecond line here\nthird line here\n")
	landedGitT(t, clone, "add", ".")
	landedGitT(t, clone, "commit", "-q", "-m", "one")
	landedGitT(t, clone, "push", "-q", "-u", "origin", "main")
	landedGitT(t, clone, "remote", "set-head", "origin", "main")

	// Squashed, then main rewords the very line the branch wrote.
	sq := filepath.Join(root, "sq")
	landedGitT(t, clone, "worktree", "add", "-q", "-b", "sq", sq, "origin/main")
	write(sq, "a.txt", "first line here\nsecond line changed by sq\nthird line here\n")
	landedGitT(t, sq, "commit", "-q", "-am", "sq one")
	write(sq, "b.txt", "a new file from sq\n")
	landedGitT(t, sq, "add", ".")
	landedGitT(t, sq, "commit", "-q", "-m", "sq two")
	landedGitT(t, clone, "merge", "-q", "--squash", "sq")
	landedGitT(t, clone, "commit", "-q", "-m", "sq (squashed)")
	write(clone, "a.txt", "first line here\nsecond line reworded on main\nthird line here\n")
	write(clone, "b.txt", "a new file from sq, edited on main\n")
	landedGitT(t, clone, "commit", "-q", "-am", "reword")
	landedGitT(t, clone, "push", "-q", "origin", "main")
	if l := landedState(t, sq); l == nil || l.state != "landed" || l.ahead != 0 {
		t.Fatalf("squashed, then edited on main: %+v", l)
	}

	// Rebased onto main and fast-forwarded, the branch left behind on its
	// old base; then main takes the file away.
	rb := filepath.Join(root, "rb")
	landedGitT(t, clone, "worktree", "add", "-q", "-b", "rb", rb, "origin/main")
	write(rb, "c.txt", "rebased file content\n")
	landedGitT(t, rb, "add", ".")
	landedGitT(t, rb, "commit", "-q", "-m", "rb")
	write(clone, "d.txt", "something else on main\n")
	landedGitT(t, clone, "add", ".")
	landedGitT(t, clone, "commit", "-q", "-m", "d")
	landedGitT(t, clone, "cherry-pick", "rb")
	landedGitT(t, clone, "rm", "-q", "c.txt")
	landedGitT(t, clone, "commit", "-q", "-m", "drop c")
	landedGitT(t, clone, "push", "-q", "origin", "main")
	if l := landedState(t, rb); l == nil || l.state != "landed" {
		t.Fatalf("rebased, then removed on main: %+v", l)
	}

	// A line main never had.
	own := filepath.Join(root, "own")
	landedGitT(t, clone, "worktree", "add", "-q", "-b", "own", own, "origin/main")
	write(own, "e.txt", "never merged anywhere\n")
	landedGitT(t, own, "add", ".")
	landedGitT(t, own, "commit", "-q", "-m", "own")
	if l := landedState(t, own); l == nil || l.state != "ahead" || l.ahead != 1 {
		t.Fatalf("not merged: %+v", l)
	}
	// Taken by main except for one line, out of few: still not merged.
	write(own, "e.txt", "never merged anywhere\nanother line not on main\n")
	landedGitT(t, own, "commit", "-q", "-am", "own two")
	landedGitT(t, clone, "checkout", "-q", "own", "--", "e.txt")
	write(clone, "e.txt", "never merged anywhere\n")
	landedGitT(t, clone, "add", ".")
	landedGitT(t, clone, "commit", "-q", "-m", "half of own")
	landedGitT(t, clone, "push", "-q", "origin", "main")
	if l := landedState(t, own); l == nil || l.state != "ahead" {
		t.Fatalf("half merged: %+v", l)
	}
}

// A shared folder's uncommitted changes count only on the chats that ran
// when they were written.
func TestLandedOwn(t *testing.T) {
	min := int64(60_000)
	dirty := &herdrLanded{state: "dirty", branch: "main", base: "origin/main", changes: 3}
	times := []int64{100 * min, 200 * min, 0}
	cases := []struct {
		p       landedPane
		state   string
		changes int
	}{
		{landedPane{}, "dirty", 3},                                   // no time: the folder's
		{landedPane{since: 90 * min, active: 110 * min}, "dirty", 2}, // one, and the unknown
		{landedPane{since: 300 * min, active: 310 * min}, "dirty", 1},
		{landedPane{since: 201 * min, active: 400 * min}, "dirty", 2}, // within the slack
		{landedPane{active: 150 * min}, "dirty", 2},
	}
	for _, c := range cases {
		got := landedOwn(dirty, times, c.p)
		if got.state != c.state || got.changes != c.changes {
			t.Errorf("%+v: %+v", c.p, got)
		}
	}
	known := []int64{100 * min, 200 * min, 210 * min}
	if got := landedOwn(dirty, known, landedPane{since: 300 * min, active: 310 * min}); got.state != "landed" || got.changes != 0 {
		t.Errorf("none its own: %+v", got)
	}
	ahead := &herdrLanded{state: "dirty", branch: "f", base: "origin/main", changes: 1, ahead: 2}
	if got := landedOwn(ahead, []int64{100 * min}, landedPane{since: 300 * min}); got.state != "ahead" || got.ahead != 2 {
		t.Errorf("none its own, ahead: %+v", got)
	}
	if got := landedOwn(dirty, times[:2], landedPane{since: 300 * min}); got != dirty {
		t.Errorf("times that don't match: %+v", got)
	}
}

func TestLandedTimes(t *testing.T) {
	top := t.TempDir()
	os.MkdirAll(filepath.Join(top, "dir"), 0o755)
	os.WriteFile(filepath.Join(top, "dir", "a b.txt"), nil, 0o644)
	os.WriteFile(filepath.Join(top, "new.txt"), nil, 0o644)
	os.WriteFile(filepath.Join(top, "é.txt"), nil, 0o644)
	old := time.Now().Add(-time.Hour)
	older := old.Add(-time.Hour)
	os.Chtimes(filepath.Join(top, "dir"), old, old)
	os.Chtimes(filepath.Join(top, "é.txt"), older, older)
	got := landedTimes(top, []string{
		` M "dir/a b.txt"`,
		`R  old.txt -> new.txt`,
		` D dir/gone.txt`,
		`?? "\303\251.txt"`,
		`x`,
	})
	if got[0] == 0 || got[1] == 0 || got[3] != older.UnixMilli() || got[4] != 0 {
		t.Fatalf("%v", got)
	}
	if d := got[2] - old.UnixMilli(); d < -1000 || d > 1000 {
		t.Fatalf("deleted file: its folder's time, %v", got)
	}
}
