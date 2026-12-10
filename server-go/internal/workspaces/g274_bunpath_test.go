package workspaces

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
)

// TestG274PreviewBunPath: a preview of a bun project takes the bun binary
// from Service.BunPath (the server's resolveBunPath, Go's own while Node is
// idle), so starting it no longer needs the bridge.
func TestG274PreviewBunPath(t *testing.T) {
	db := prCheckoutDB(t)
	dir := filepath.Join(t.TempDir(), "proj")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "package.json"), []byte(`{"scripts":{"dev":"x"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO workspaces (id, path, name, show_in_list, is_worktree, created_at, updated_at) VALUES ('g274', ?, 'P', 1, 0, 'c', 'u')`, dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { previews.stop("g274") })
	calls := 0
	var answer string
	var fail error
	s := &Service{DB: func() *sql.DB { return db }, BunPath: func(context.Context) (string, error) {
		calls++
		return answer, fail
	}}
	r := router.New("")
	s.Register(r)
	const target = "/api/workspaces/g274/preview/start"

	// No bundled bun: answered in Go with startServer's error.
	w, err := routetest.Do(t, r, http.MethodPost, target, `{}`)
	if err != nil || calls != 1 || !strings.Contains(w.Body.String(), "Bundled Bun binary not found") {
		t.Fatalf("no bun: %v calls %d %s", err, calls, w.Body.String())
	}

	// The resolver failing leaves the request to Node.
	fail = errors.New("boom")
	if _, err := routetest.Do(t, r, http.MethodPost, target, `{}`); !errors.Is(err, httpx.ErrDefer) || calls != 2 {
		t.Fatalf("resolver error: %v calls %d", err, calls)
	}

	// Neither a resolver nor a bridge: Node's.
	s.BunPath = nil
	if _, err := routetest.Do(t, r, http.MethodPost, target, `{}`); !errors.Is(err, httpx.ErrDefer) {
		t.Fatalf("no resolver: %v", err)
	}
}
