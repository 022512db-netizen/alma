package workspaces

import (
	"errors"
	"io/fs"
	"testing"
)

// G448: a git that is not on PATH fails as Node's spawn does, so the
// routes answer in Go (status: not a repository) instead of waking Node.
func TestG448NoGit(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", t.TempDir())
	g := &git{cwd: dir}
	if _, err := g.run("status"); err == nil || err.Error() != "spawn git ENOENT" {
		t.Fatalf("no git: %v", err)
	}
	if ok, err := g.isRepo(); ok || err != nil {
		t.Fatalf("isRepo %v %v", ok, err)
	}
	if err := spawnStartErr("ssh", &fs.PathError{Op: "fork/exec", Path: "/x/ssh", Err: fs.ErrPermission}); err.Error() != "spawn ssh EACCES" {
		t.Errorf("EACCES: %v", err)
	}
	if err := spawnStartErr("git", errors.New("other")); err != errSpawn {
		t.Errorf("other: %v", err)
	}
}
