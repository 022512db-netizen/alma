package workspaces

import (
	"database/sql"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
)

// G422: a workspace whose path is a file lists no worktrees in Go (Node's
// getWorktrees catches the spawn error); the git routes that still defer
// say why. No git runs: the cwd check comes first.
func TestG422WorktreesNotDir(t *testing.T) {
	file := filepath.Join(t.TempDir(), "notes.txt")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	db := prCheckoutDB(t)
	for _, q := range []string{
		`CREATE TABLE remote_hosts (id TEXT PRIMARY KEY)`,
		`INSERT INTO workspaces (id, path, name, show_in_list, is_worktree, created_at, updated_at) VALUES ('f', '` + file + `', 'f', 1, 0, 'c', 'u')`,
		`INSERT INTO workspaces (id, path, name, show_in_list, is_worktree, created_at, updated_at) VALUES ('rel', 'some/rel', 'r', 1, 0, 'c', 'u')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	s := &Service{DB: func() *sql.DB { return db }}
	r := router.New("")
	s.Register(r)
	if got := jsonx.MarshalString(routetest.Obj(t, r, http.MethodGet, "/api/workspaces/f/git/worktrees", "", 200)); got != `{"worktrees":[]}` {
		t.Fatal(got)
	}
	_, err := routetest.Do(t, r, http.MethodGet, "/api/workspaces/rel/git/worktrees", "")
	if !errors.Is(err, httpx.ErrDefer) || httpx.DeferWhy(err) != errNotDirWhy {
		t.Fatalf("relative path: %v", err)
	}
	if _, err := routetest.Do(t, r, http.MethodGet, "/api/workspaces/f/git/status", ""); httpx.DeferWhy(err) != errNotDirWhy {
		t.Fatalf("status: %v", err)
	}
}
