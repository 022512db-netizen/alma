package workspaces

import (
	"database/sql"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
)

// Workspaces on several hosts can share a path (/root/projects on A, B and
// C). Each workspace's files belong to its own host: a remote one goes to
// Node, which scopes the request to that row's host, and a local one is read
// here even when a remote row with the same path came first. The first row
// with the path used to decide for all of them (Discord: Notalk).
func TestFilesSamePathOnSeveralHosts(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "local.txt"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	db := turnProjectDB(t)
	for _, w := range [][2]string{{"wa", "host-a"}, {"wb", "host-b"}, {"wc", "host-c"}, {"wl", ""}} {
		var host any
		if w[1] != "" {
			host = w[1]
		}
		if _, err := db.Exec(`INSERT INTO workspaces (id, path, name, remote_host_id, is_temporary, show_in_list, is_session, is_worktree, auto_worktree, created_at, updated_at)
VALUES (?, ?, 'projects', ?, 0, 1, 0, 0, 0, 'c', 'u')`, w[0], dir, host); err != nil {
			t.Fatal(err)
		}
	}
	s := &Service{DB: func() *sql.DB { return db }}
	r := router.New("")
	s.Register(r)

	for _, id := range []string{"wa", "wb", "wc"} {
		if _, err := routetest.Do(t, r, http.MethodGet, "/api/workspaces/"+id+"/files", ""); !errors.Is(err, httpx.ErrDefer) {
			t.Fatalf("%s: remote workspace served here (%v), want Node's turn", id, err)
		}
	}
	o := routetest.Obj(t, r, http.MethodGet, "/api/workspaces/wl/files", "", 200)
	if got := jsonx.MarshalString(o.Val("files")); !strings.Contains(got, `"local.txt"`) {
		t.Fatalf("local workspace tree: %s", got)
	}
}
