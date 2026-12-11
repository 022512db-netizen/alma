package workspaces

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"testing"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
)

// G379: a remote workspace's file tree is its host daemon's tree call,
// answered in Go instead of waking Node.
func TestG379RemoteTree(t *testing.T) {
	t.Setenv("ALMA_NODE_REMOTE_TREE", "")
	db := prCheckoutDB(t)
	for _, w := range [][3]string{{"r", "/srv/proj", "h1"}, {"nohost", "/srv/proj", "h-deleted"}, {"empty", "", "h1"}} {
		if _, err := db.Exec(`INSERT INTO workspaces (id, path, name, remote_host_id, show_in_list, is_worktree, created_at, updated_at) VALUES (?, ?, 'p', ?, 1, 0, 'c', 'u')`, w[0], w[1], w[2]); err != nil {
			t.Fatal(err)
		}
	}
	var calls []string
	s := &Service{DB: func() *sql.DB { return db }}
	r := router.New("")
	s.Register(r)
	if _, err := routetest.Do(t, r, http.MethodGet, "/api/workspaces/r/files", ""); httpx.DeferWhy(err) != "remote workspace tree" {
		t.Errorf("no RemoteTree: %v", err)
	}
	s.RemoteTree = func(_ context.Context, host, p string, hidden bool) (any, error) {
		calls = append(calls, host+"|"+p+"|"+map[bool]string{true: "hidden", false: "-"}[hidden])
		if host != "h1" {
			return nil, errors.New("Remote host not found: " + host + ". It may have been deleted — reselect the project's host in settings.")
		}
		return jsonx.Parse([]byte(`[{"name":"src","path":"src","type":"directory","children":[{"name":"a.go","path":"src/a.go","type":"file"}]}]`))
	}
	if got := jsonx.MarshalString(routetest.Obj(t, r, http.MethodGet, "/api/workspaces/r/files?showHiddenFiles=true", "", 200)); got != `{"files":[{"name":"src","path":"src","type":"directory","children":[{"name":"a.go","path":"src/a.go","type":"file"}]}],"workspacePath":"/srv/proj"}` {
		t.Errorf("tree %s", got)
	}
	if got := jsonx.MarshalString(routetest.Obj(t, r, http.MethodGet, "/api/workspaces/nohost/files", "", 500)); got != `{"error":"Failed to get workspace files: Remote host not found: h-deleted. It may have been deleted — reselect the project's host in settings."}` {
		t.Errorf("deleted host %s", got)
	}
	if got := jsonx.MarshalString(calls); got != `["h1|/srv/proj|hidden","h-deleted|/srv/proj|-"]` {
		t.Errorf("calls %s", got)
	}
	routetest.Obj(t, r, http.MethodGet, "/api/workspaces/missing/files", "", 404)
	if _, err := routetest.Do(t, r, http.MethodGet, "/api/workspaces/empty/files", ""); httpx.DeferWhy(err) != "remote workspace tree" {
		t.Errorf("empty path: %v", err)
	}
	t.Setenv("ALMA_NODE_REMOTE_TREE", "1")
	if _, err := routetest.Do(t, r, http.MethodGet, "/api/workspaces/r/files", ""); !errors.Is(err, errDefer) {
		t.Errorf("kill switch: %v", err)
	}
}
