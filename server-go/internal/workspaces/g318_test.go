package workspaces

import (
	"database/sql"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
)

// G318: findHtmlFiles on Windows too: readdir in the file system's order
// (NTFS: case-insensitive), links (any reparse point) neither followed nor
// listed.
func TestG318FindHTMLOrder(t *testing.T) {
	root := t.TempDir()
	for _, f := range []string{"a.html", "B.html", "sub/c.htm"} {
		p := filepath.Join(root, filepath.FromSlash(f))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	links := os.Symlink(filepath.Join(root, "sub"), filepath.Join(root, "dirlink")) == nil &&
		os.Symlink(filepath.Join(root, "a.html"), filepath.Join(root, "l.html")) == nil
	if !links {
		t.Log("no symlinks here: the link cases are left out")
	}
	want := []string{"B.html", "a.html", filepath.Join("sub", "c.htm")}
	if runtime.GOOS == "windows" {
		want = []string{"a.html", "B.html", filepath.Join("sub", "c.htm")}
	}
	got, ok := findHTMLFiles(root, root, 3)
	if !ok || !reflect.DeepEqual(got, want) {
		t.Fatalf("%v %q, want %q", ok, got, want)
	}
	typ, _, port, ok := detectProjectType(root)
	if !ok || typ != "static" || port != 3000 {
		t.Fatal(typ, port, ok)
	}
}

// The routes answer in Go on every OS.
func TestG318PreviewRoutes(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "index.html"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	db := turnProjectDB(t)
	if _, err := db.Exec(`INSERT INTO workspaces (id, path, name, remote_host_id, is_temporary, show_in_list, is_session, is_worktree, auto_worktree, created_at, updated_at)
VALUES ('w', ?, 'p', NULL, 0, 1, 0, 0, 0, 'c', 'u')`, root); err != nil {
		t.Fatal(err)
	}
	s := &Service{DB: func() *sql.DB { return db }}
	r := router.New("")
	s.Register(r)
	o := routetest.Obj(t, r, http.MethodGet, "/api/workspaces/w/preview/detect", "", 200)
	if got := jsonx.MarshalString(o); got != `{"type":"static","command":"","defaultPort":3000}` {
		t.Fatal(got)
	}
	o = routetest.Obj(t, r, http.MethodGet, "/api/workspaces/w/preview/html-files", "", 200)
	if got := jsonx.MarshalString(o); got != `{"htmlFiles":["index.html"]}` {
		t.Fatal(got)
	}
}
