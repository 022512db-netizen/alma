package workspaces

import (
	"database/sql"
	"net/http"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
)

// G392: adopting a worktree of a remote workspace is answered in Go with
// Node's 400, before any git runs.
func TestG392RemoteAdopt(t *testing.T) {
	db := prCheckoutDB(t)
	for _, q := range []string{
		`CREATE TABLE remote_hosts (id TEXT PRIMARY KEY)`,
		`INSERT INTO workspaces (id, path, name, remote_host_id, show_in_list, is_worktree, created_at, updated_at) VALUES ('r', '/srv/proj', 'p', 'h1', 1, 0, 'c', 'u')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	s := &Service{DB: func() *sql.DB { return db }}
	r := router.New("")
	s.Register(r)
	const target = "/api/workspaces/r/git/worktrees"
	if got := jsonx.MarshalString(routetest.Obj(t, r, http.MethodPost, target, `{"existingPath":"/srv/feat"}`, 400)); got != `{"error":"Not available for a remote project"}` {
		t.Errorf("adopt %s", got)
	}
	routetest.Obj(t, r, http.MethodPost, target, `{"existingPath":""}`, 400)
	if got := jsonx.MarshalString(routetest.Obj(t, r, http.MethodPost, "/api/workspaces/nope/git/worktrees", `{"existingPath":"/srv/feat"}`, 404)); got != `{"error":"Workspace not found"}` {
		t.Errorf("missing %s", got)
	}
}
