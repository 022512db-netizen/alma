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

// TestG185AdditionalPaths: PUT /api/workspaces/:id/additional-paths, as
// projectFolders.ts answers it.
func TestG185AdditionalPaths(t *testing.T) {
	root := t.TempDir()
	main := filepath.Join(root, "main")
	a, b := filepath.Join(root, "a"), filepath.Join(root, "b")
	for _, d := range []string{main, a, b} {
		if err := os.Mkdir(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	home := filepath.Join(root, "home")
	if err := os.MkdirAll(filepath.Join(home, "h"), 0o755); err != nil {
		t.Fatal(err)
	}
	oldHome := foldersHome
	foldersHome = func() (string, error) { return home, nil }
	t.Cleanup(func() { foldersHome = oldHome })

	db := turnProjectDB(t)
	for _, w := range [][3]string{{"wl", main, ""}, {"wr", "/srv/app", "host-a"}} {
		var host any
		if w[2] != "" {
			host = w[2]
		}
		if _, err := db.Exec(`INSERT INTO workspaces (id, path, name, remote_host_id, is_temporary, show_in_list, is_session, is_worktree, auto_worktree, created_at, updated_at)
VALUES (?, ?, 'p', ?, 0, 1, 0, 0, 0, 'c', 'u')`, w[0], w[1], host); err != nil {
			t.Fatal(err)
		}
	}
	s := &Service{DB: func() *sql.DB { return db }}
	r := router.New("")
	s.Register(r)
	put := func(id, body string, status int) *jsonx.Object {
		t.Helper()
		return routetest.Obj(t, r, http.MethodPut, "/api/workspaces/"+id+"/additional-paths", body, status)
	}
	stored := func(id string) (v sql.NullString) {
		t.Helper()
		if err := db.QueryRow(`SELECT additional_paths FROM workspaces WHERE id = ?`, id).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return
	}
	js := func(v any) string { return jsonx.MarshalString(v) }

	if got := js(put("none", `{"paths":[]}`, 404)); got != `{"error":"Workspace not found"}` {
		t.Fatal(got)
	}
	for _, body := range []string{`{}`, `{"paths":"x"}`, `{"paths":[1]}`} {
		if got := js(put("wl", body, 400)); got != `{"error":"paths must be an array of folder paths"}` {
			t.Fatalf("%s: %s", body, got)
		}
	}
	if got := js(put("wl", `{"paths":["rel/x"]}`, 400)); got != `{"error":"Not an absolute path: rel/x"}` {
		t.Fatal(got)
	}
	gone := filepath.Join(root, "gone")
	if got := js(put("wl", `{"paths":[`+js(gone)+`]}`, 400)); got != js(map[string]any{"error": "Folder not found: " + gone}) {
		t.Fatal(got)
	}

	// Trimmed, the main folder and duplicates dropped, ~ expanded.
	body := `{"paths":[` + strings.Join([]string{js(" " + a + " "), js(""), js(main), js(a + string(filepath.Separator)), js(b), js("~/h")}, ",") + `]}`
	o := put("wl", body, 200)
	want := js([]any{a, b, filepath.Join(home, "h")})
	if o.Val("id") != "wl" || o.Val("additionalPaths") != want {
		t.Fatalf("updated: %s", js(o))
	}
	if v := stored("wl"); v.String != want {
		t.Fatalf("stored %v", v)
	}
	// None: the column is null again.
	if o := put("wl", `{"paths":["  "]}`, 200); o.Val("additionalPaths") != nil {
		t.Fatalf("cleared: %s", js(o))
	}
	if v := stored("wl"); v.Valid {
		t.Fatalf("stored %v", v)
	}

	// Remote: a path on the host, not checked here; trailing slashes off.
	if got := js(put("wr", `{"paths":["srv"]}`, 400)); got != `{"error":"Not an absolute path: srv"}` {
		t.Fatal(got)
	}
	o = put("wr", `{"paths":["/srv/app/","/data/","~/x","/data"]}`, 200)
	if o.Val("additionalPaths") != `["/data","~/x"]` {
		t.Fatalf("remote: %s", js(o))
	}

	// At most 32.
	var many []string
	for i := 0; i <= MaxAdditionalPaths; i++ {
		many = append(many, js("/d"+strings.Repeat("x", i)))
	}
	if got := js(put("wr", `{"paths":[`+strings.Join(many, ",")+`]}`, 400)); got != `{"error":"A project can have at most 32 additional folders"}` {
		t.Fatal(got)
	}

	// A body Go does not read goes to Node.
	if _, err := routetest.Do(t, r, http.MethodPut, "/api/workspaces/wl/additional-paths", `{"paths":["\ud800"]}`); !errors.Is(err, httpx.ErrDefer) {
		t.Fatalf("lone surrogate: %v", err)
	}
}
