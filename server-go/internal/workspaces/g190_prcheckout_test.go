package workspaces

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/routetest"
)

// fakePRGh answers gh pr view with view and gh pr checkout with checkout
// (its error message), recording every call as "dir|args".
type fakePRGh struct {
	view     string
	viewMsg  string
	checkout func(dir string) string
	calls    []string
}

func (f *fakePRGh) run(_ bool, dir string, args ...string) (string, string, bool) {
	f.calls = append(f.calls, dir+"|"+strings.Join(args, " "))
	if args[1] == "view" {
		return f.view, f.viewMsg, true
	}
	if f.checkout != nil {
		return "", f.checkout(dir), true
	}
	return "", "", true
}

func prCheckoutRepo(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(home, "gitconfig"))
	for _, kv := range [][2]string{{"GIT_AUTHOR_NAME", "t"}, {"GIT_AUTHOR_EMAIL", "t@example.invalid"}, {"GIT_COMMITTER_NAME", "t"}, {"GIT_COMMITTER_EMAIL", "t@example.invalid"}} {
		t.Setenv(kv[0], kv[1])
	}
	repo := filepath.Join(t.TempDir(), "repo")
	for _, args := range [][]string{{"init", "-q", "-b", "main", repo}, {"-C", repo, "commit", "-q", "--allow-empty", "-m", "a"}} {
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	return repo
}

func prRow(t *testing.T, db *sql.DB, id string) (path, name, branch, parent string, num any, url, state, base any, show int) {
	t.Helper()
	if err := db.QueryRow(`SELECT path, name, coalesce(worktree_branch, ''), coalesce(parent_workspace_id, ''), pr_number, pr_url, pr_state, pr_base_branch, show_in_list FROM workspaces WHERE id = ?`, id).
		Scan(&path, &name, &branch, &parent, &num, &url, &state, &base, &show); err != nil {
		t.Fatal(err)
	}
	return
}

// prCheckoutDB is sessionDB with pr_number an INTEGER column, as the
// app's table has it.
func prCheckoutDB(t *testing.T) *sql.DB {
	cols := make([]string, len(columns))
	for i, c := range columns {
		cols[i] = `"` + c.col + `"`
		if c.kind == 'b' && c.notNull {
			cols[i] += " INTEGER NOT NULL DEFAULT 0"
		}
		if c.col == "pr_number" {
			cols[i] += " INTEGER"
		}
	}
	return routetest.DB(t, `CREATE TABLE workspaces (`+strings.Join(cols, ", ")+`)`)
}

func TestG190PRCheckout(t *testing.T) {
	repo := prCheckoutRepo(t)
	db := prCheckoutDB(t)
	ctx := context.Background()
	if _, err := db.Exec(`INSERT INTO workspaces (id, path, name, show_in_list, is_worktree, created_at, updated_at) VALUES ('w', ?, 'Repo', 1, 0, 'c', 'u')`, repo); err != nil {
		t.Fatal(err)
	}
	ws, err := byID(ctx, db, "w")
	if err != nil || ws == nil {
		t.Fatal(ws, err)
	}
	var setups []string
	prCheckoutSetup = func(dir string) { setups = append(setups, dir) }
	t.Cleanup(func() { prCheckoutSetup = runDependencySetup })
	s := &Service{}
	const view = `{"number":7,"url":"https://example.invalid/pr/7","state":"OPEN","headRefName":"feat/x","baseRefName":"main"}`

	// gh pr view failing is the 500.
	f := &fakePRGh{viewMsg: "no pull requests found"}
	if _, msg, err := s.prCheckout(ctx, db, ws, "7", false, f.run); err != nil || msg != "no pull requests found" {
		t.Fatalf("view failure: %q %v", msg, err)
	}

	// local: gh pr checkout in the project, the project answered.
	f = &fakePRGh{view: view}
	id, msg, err := s.prCheckout(ctx, db, ws, "007", true, f.run)
	if err != nil || msg != "" || id != "w" {
		t.Fatalf("local: %q %q %v", id, msg, err)
	}
	if strings.Join(f.calls, ";") != repo+"|pr view 7 --json "+prFields+";"+repo+"|pr checkout 7" {
		t.Fatalf("local calls: %v", f.calls)
	}

	// worktree: a detached worktree beside the project, the PR checked out
	// in it, a workspace for it.
	target := filepath.Join(filepath.Dir(repo), "repo-pr-7")
	f = &fakePRGh{view: view}
	id, msg, err = s.prCheckout(ctx, db, ws, "7", false, f.run)
	if err != nil || msg != "" || id == "" || id == "w" {
		t.Fatalf("worktree: %q %q %v", id, msg, err)
	}
	if f.calls[1] != target+"|pr checkout 7" {
		t.Fatalf("checkout ran in %v", f.calls)
	}
	if _, err := os.Stat(filepath.Join(target, ".git")); err != nil {
		t.Fatalf("no worktree: %v", err)
	}
	p, name, branch, parent, num, url, state, base, show := prRow(t, db, id)
	if p != target || name != "Repo (feat/x)" || branch != "feat/x" || parent != "w" || show != 1 {
		t.Fatalf("row: %s %s %s %s %d", p, name, branch, parent, show)
	}
	if num != int64(7) || url != "https://example.invalid/pr/7" || state != "OPEN" || base != "main" {
		t.Fatalf("pr fields: %v %v %v %v", num, url, state, base)
	}
	if len(setups) != 1 || setups[0] != target {
		t.Fatalf("setup: %v", setups)
	}

	// Again: the worktree already holding the PR.
	f = &fakePRGh{view: view}
	if again, _, err := s.prCheckout(ctx, db, ws, "7", false, f.run); err != nil || again != id || len(f.calls) != 1 {
		t.Fatalf("again: %q %v %v", again, err, f.calls)
	}

	// A folder already at <name>-pr-8: <name>-pr-8-2. gh failing there
	// takes the worktree away again and is the 500.
	if err := os.Mkdir(filepath.Join(filepath.Dir(repo), "repo-pr-8"), 0o755); err != nil {
		t.Fatal(err)
	}
	view8 := strings.ReplaceAll(strings.ReplaceAll(view, "7", "8"), "feat/x", "feat/y")
	f = &fakePRGh{view: view8, checkout: func(string) string { return "GraphQL: Could not resolve" }}
	if _, msg, err := s.prCheckout(ctx, db, ws, "8", false, f.run); err != nil || msg != "GraphQL: Could not resolve" {
		t.Fatalf("checkout failure: %q %v", msg, err)
	}
	second := filepath.Join(filepath.Dir(repo), "repo-pr-8-2")
	if f.calls[1] != second+"|pr checkout 8" {
		t.Fatalf("second target: %v", f.calls)
	}
	if _, err := os.Stat(second); !os.IsNotExist(err) {
		t.Fatalf("failed worktree left behind: %v", err)
	}

	// The branch already has a worktree of its own: that one, its hidden
	// workspace given the PR.
	used := filepath.Join(t.TempDir(), "elsewhere")
	if err := os.Mkdir(used, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO workspaces (id, path, name, show_in_list, is_worktree, created_at, updated_at) VALUES ('h', ?, 'Hidden', 0, 1, 'c', 'u')`, used+string(filepath.Separator)); err != nil {
		t.Fatal(err)
	}
	f = &fakePRGh{view: view8, checkout: func(string) string {
		return "fatal: 'feat/y' is already used by worktree at '" + used + "'"
	}}
	if got, msg, err := s.prCheckout(ctx, db, ws, "8", false, f.run); err != nil || msg != "" || got != "h" {
		t.Fatalf("used: %q %q %v", got, msg, err)
	}
	if _, _, _, _, num, _, state, _, _ := prRow(t, db, "h"); num != int64(8) || state != "OPEN" {
		t.Fatalf("hidden row: %v %v", num, state)
	}

	// A head that is not a string, or a number Number() makes Infinity, is
	// Node's.
	f = &fakePRGh{view: `{"number":9,"headRefName":9}`}
	if _, _, err := s.prCheckout(ctx, db, ws, "9", false, f.run); !errors.Is(err, errDefer) {
		t.Fatalf("head: %v", err)
	}
	if _, _, err := s.prCheckout(ctx, db, ws, "1"+strings.Repeat("0", 400), false, f.run); !errors.Is(err, errDefer) {
		t.Fatalf("infinity: %v", err)
	}
	if len(setups) != 1 {
		t.Fatalf("setup ran again: %v", setups)
	}
}

func TestG190NodePaths(t *testing.T) {
	sep := string(filepath.Separator)
	p := filepath.Join(sep+"a", "b") + sep
	if nodeBasename(p) != "b" || nodeDirname(p) != sep+"a" {
		t.Fatalf("%q %q", nodeBasename(p), nodeDirname(p))
	}
	if !numEquals(int64(3), 3) || !numEquals(3.0, 3) || numEquals("3", 3) || numEquals(nil, 0) {
		t.Fatal("numEquals")
	}
}
