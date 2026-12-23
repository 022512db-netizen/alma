package workspaces

import (
	"context"
	"database/sql"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestProjectForFolder(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	old := folderTempDirs
	folderTempDirs = nil // the test's own folders are temporary ones
	t.Cleanup(func() { folderTempDirs = old })
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("TMPDIR", filepath.Join(base, "tmp"))
	t.Setenv("TMP", filepath.Join(base, "tmp"))
	t.Setenv("TEMP", filepath.Join(base, "tmp"))
	home := filepath.Join(base, "home")
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	mk := func(p ...string) string {
		d := filepath.Join(append([]string{base}, p...)...)
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
		return d
	}
	run := func(dir string, args ...string) {
		cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@t"}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	repo := mk("home", "code", "repo")
	run(repo, "init", "-q")
	run(repo, "commit", "-q", "--allow-empty", "-m", "x")
	pkg := mk("home", "code", "repo", "pkg", "deep")
	wt := filepath.Join(base, "home", "code", "repo-wt")
	run(repo, "worktree", "add", "-q", wt)
	notes := mk("home", "notes")
	notesSub := mk("home", "notes", "2026")
	mk("tmp", "x")

	ctx := context.Background()
	db := sessionDB(t)
	s := &Service{DB: func() *sql.DB { return db }}
	get := func(dir string) string {
		t.Helper()
		id, err := s.ProjectForFolder(ctx, dir)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	row := func(id string) (path string, listed bool) {
		t.Helper()
		if err := db.QueryRow(`SELECT "path", "show_in_list" FROM workspaces WHERE id = ?`, id).Scan(&path, &listed); err != nil {
			t.Fatalf("workspace %q: %v", id, err)
		}
		return
	}
	add := func(path string, listed bool) string {
		t.Helper()
		now := nowISO()
		ws, err := insertWorkspace(ctx, db, newWorkspace{path: path, name: filepath.Base(path), showInList: listed, createdAt: now, updatedAt: now})
		if err != nil {
			t.Fatal(err)
		}
		return ws.ID()
	}

	// No project yet: the repository becomes one, listed, once.
	id := get(pkg)
	if p, listed := row(id); p != repo || !listed {
		t.Fatalf("made %q listed %v, want %q listed", p, listed, repo)
	}
	if again := get(repo); again != id {
		t.Fatalf("a second project %q for the same repository", again)
	}
	// A project deeper in the repository is the closer one.
	deep := add(filepath.Join(repo, "pkg"), true)
	if got := get(pkg); got != deep {
		t.Fatalf("got %q, want the package's own project", got)
	}
	// A linked worktree keeps its own folder and is not listed.
	w := get(wt)
	if p, listed := row(w); p != wt || listed {
		t.Fatalf("worktree: %q listed %v", p, listed)
	}
	// Outside git, the project over the folder.
	n := add(notes, true)
	if got := get(notesSub); got != n {
		t.Fatalf("got %q, want the notes project", got)
	}
	// A hidden row becomes the project.
	other := mk("home", "code", "other")
	h := add(other, false)
	if got := get(other); got != h {
		t.Fatalf("got %q, want the hidden row", got)
	}
	if _, listed := row(h); !listed {
		t.Fatal("the hidden row stayed hidden")
	}
	// Home and temporary folders are worked in, not listed.
	for _, d := range []string{home, filepath.Join(base, "tmp", "x")} {
		if p, listed := row(get(d)); p != d || listed {
			t.Fatalf("%s: %q listed %v", d, p, listed)
		}
	}
	// An archived project stays away, and a folder not here has none.
	if _, err := db.Exec(`UPDATE workspaces SET "archived_at" = 'x' WHERE id = ?`, h); err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{other, filepath.Join(base, "gone"), "", "relative"} {
		if got := get(d); got != "" {
			t.Fatalf("%q: got %q, want none", d, got)
		}
	}
}
