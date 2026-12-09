package workspaces

import (
	"database/sql"
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/router"
)

func TestG161FilesUpload(t *testing.T) {
	db := sessionDB(t)
	root := t.TempDir()
	for _, q := range []string{
		`INSERT INTO workspaces ("id", "path", "name", "created_at", "updated_at") VALUES ('w1', '` + root + `', 'w', '', '')`,
		`INSERT INTO workspaces ("id", "path", "name", "remote_host_id", "created_at", "updated_at") VALUES ('w2', '/srv/x', 'x', 'h1', '', '')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	s := &Service{DB: func() *sql.DB { return db }}
	reg := router.New("")
	s.Register(reg)
	do := func(target, ct, body string) (int, string, error) {
		t.Helper()
		req := httptest.NewRequest("POST", target, strings.NewReader(body))
		if ct != "" {
			req.Header.Set("Content-Type", ct)
		}
		rt := reg.Lookup(req)
		if rt == nil {
			t.Fatal("no route", target)
		}
		rec := httptest.NewRecorder()
		err := rt.Handler(rec, req, []byte(body), false)
		return rec.Code, strings.TrimSpace(rec.Body.String()), err
	}
	bin := "application/octet-stream"
	if code, b, _ := do("/api/workspaces/w1/files-upload", bin, "x"); code != 400 || b != `{"error":"File path is required"}` {
		t.Fatal(code, b)
	}
	if code, b, _ := do("/api/workspaces/nope/files-upload?path=a.txt", bin, "x"); code != 404 {
		t.Fatal(code, b)
	}
	if code, b, _ := do("/api/workspaces/w1/files-upload?path=docs/a.txt", bin, "hello"); code != 200 || b != `{"success":true,"path":"docs/a.txt","bytes":5}` {
		t.Fatal(code, b)
	}
	if got, _ := os.ReadFile(filepath.Join(root, "docs", "a.txt")); string(got) != "hello" {
		t.Fatal(string(got))
	}
	// unique=1 keeps the file there and writes "a 2.txt", then "a 3.txt".
	for _, want := range []string{"docs/a 2.txt", "docs/a 3.txt"} {
		if code, b, _ := do("/api/workspaces/w1/files-upload?path=docs/a.txt&unique=1", bin, "new"); code != 200 || !strings.Contains(b, `"path":"`+want+`"`) {
			t.Fatal(code, b)
		}
	}
	if got, _ := os.ReadFile(filepath.Join(root, "docs", "a.txt")); string(got) != "hello" {
		t.Fatal("overwritten", string(got))
	}
	// Without unique it is overwritten; a dotfile keeps its name whole.
	if code, b, _ := do("/api/workspaces/w1/files-upload?path=docs/a.txt", bin, "hi"); code != 200 || !strings.Contains(b, `"bytes":2`) {
		t.Fatal(code, b)
	}
	if code, b, _ := do("/api/workspaces/w1/files-upload?path=.env", bin, "1"); code != 200 {
		t.Fatal(code, b)
	}
	if code, b, _ := do("/api/workspaces/w1/files-upload?path=.env&unique=1", bin, "2"); code != 200 || !strings.Contains(b, `"path":".env 2"`) {
		t.Fatal(code, b)
	}
	// An empty body writes an empty file.
	if code, b, _ := do("/api/workspaces/w1/files-upload?path=empty", bin, ""); code != 200 || !strings.Contains(b, `"bytes":0`) {
		t.Fatal(code, b)
	}
	for _, p := range []string{"../out.txt", ".", "a/../../x"} {
		if code, b, _ := do("/api/workspaces/w1/files-upload?path="+p, bin, "x"); code != 403 || b != `{"error":"Access denied: path traversal detected"}` {
			t.Fatal(p, code, b)
		}
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(root), "out.txt")); err == nil {
		t.Fatal("wrote outside")
	}
	// Node's: a remote workspace, a JSON or untyped body.
	for _, c := range [][3]string{
		{"/api/workspaces/w2/files-upload?path=a", bin, "x"},
		{"/api/workspaces/w1/files-upload?path=a", "application/json", `{"a":1}`},
		{"/api/workspaces/w1/files-upload?path=a", "", "x"},
	} {
		if _, _, err := do(c[0], c[1], c[2]); !errors.Is(err, httpx.ErrDefer) {
			t.Fatal(c, err)
		}
	}
}

func TestG161FreeUploadName(t *testing.T) {
	taken := map[string]bool{"a.txt": true, "a 2.txt": true, "d/x": true, "d/.rc": true}
	exists := func(p string) (bool, bool) { return taken[p], true }
	for in, want := range map[string]string{"a.txt": "a 3.txt", "b.txt": "b.txt", "d/x": "d/x 2", "d/.rc": "d/.rc 2"} {
		if got, ok, err := freeUploadName(in, exists); !ok || err != nil || got != want {
			t.Errorf("%s: %q %v %v", in, got, ok, err)
		}
	}
	all := func(string) (bool, bool) { return true, true }
	if _, ok, err := freeUploadName("z", all); !ok || err == nil || err.Error() != "No free name for z" {
		t.Fatal(ok, err)
	}
}
