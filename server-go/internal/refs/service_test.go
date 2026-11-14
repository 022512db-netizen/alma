package refs

import (
	"database/sql"
	"errors"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/store"
)

func testService(t *testing.T) (*Service, *router.Registry, *sql.DB) {
	t.Helper()
	db, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	for _, q := range []string{
		`CREATE TABLE reference_links (id INTEGER PRIMARY KEY AUTOINCREMENT, from_uri TEXT NOT NULL, to_uri TEXT NOT NULL, to_kind TEXT NOT NULL, label TEXT, thread_id TEXT, message_id TEXT, slot_id TEXT, role TEXT, source TEXT NOT NULL DEFAULT 'message', created_at TEXT NOT NULL)`,
		`CREATE TABLE reference_snippets (id TEXT PRIMARY KEY, thread_id TEXT NOT NULL, message_id TEXT, slot_id TEXT, text TEXT NOT NULL, text_hash TEXT NOT NULL, title TEXT, created_at TEXT NOT NULL)`,
		`INSERT INTO reference_links (from_uri,to_uri,to_kind,label,source,created_at) VALUES ('alma://snippet/s1','alma://project/p','project','L','manual','2026-01-01'),('alma://thread/t/message/m','alma://project/p','project',NULL,'message','2026-01-02'),('alma://thread/t/message/m','alma://thread/x','thread',NULL,'message','2026-01-03')`,
		`INSERT INTO reference_snippets VALUES ('s1','t',NULL,NULL,'hello 50% world','h',NULL,'2026-01-01'),('s2','t2',NULL,NULL,'other','h','T','2026-01-02')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	s := &Service{DB: func() *sql.DB { return db }}
	g := router.New("")
	s.Register(g)
	return s, g, db
}

func call(t *testing.T, g *router.Registry, method, path, body string) (int, string, error) {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	rt := g.Lookup(req)
	if rt == nil {
		t.Fatalf("%s %s: no route", method, path)
	}
	w := httptest.NewRecorder()
	err := rt.Handler(w, req, []byte(body), false)
	return w.Code, strings.TrimSpace(w.Body.String()), err
}

func TestReads(t *testing.T) {
	_, g, _ := testService(t)
	for _, c := range []struct{ m, p, body, want string }{
		{"GET", "/api/refs/outlinks?uri=" + "alma%3A%2F%2Fthread%2Ft%2Fmessage%2Fm", "", `{"uri":"alma://thread/t/message/m","outlinks":[{"uri":"alma://project/p","kind":"project","label":null},{"uri":"alma://thread/x","kind":"thread","label":null}]}`},
		{"GET", "/api/refs/outlinks", "", `{"error":"uri is required"}`},
		{"POST", "/api/refs/backlink-counts", `{"uris":["ALMA://project/p","alma://none/x"]}`, `{"counts":{"alma://project/p":2}}`},
		{"POST", "/api/refs/backlink-counts", `{}`, `{"counts":{}}`},
		{"GET", "/api/refs/recent?kind=project&limit=x", "", `{"items":[{"uri":"alma://project/p","kind":"project","label":"L","count":2,"lastAt":"2026-01-02"}]}`},
		{"GET", "/api/refs/snippets?q=50%25", "", `{"snippets":[{"id":"s1","thread_id":"t","message_id":null,"slot_id":null,"text":"hello 50% world","text_hash":"h","title":null,"created_at":"2026-01-01"}]}`},
		{"GET", "/api/refs/snippets?threadId=t2&limit=1", "", `{"snippets":[{"id":"s2","thread_id":"t2","message_id":null,"slot_id":null,"text":"other","text_hash":"h","title":"T","created_at":"2026-01-02"}]}`},
		{"PATCH", "/api/refs/snippets/s1", `{}`, `{"error":"title is required"}`},
		{"PATCH", "/api/refs/snippets/nope", `{"title":"x"}`, `{"error":"Snippet not found"}`},
		{"PATCH", "/api/refs/snippets/s1", `{"title":"` + strings.Repeat("x", 81) + `"}`, `{"error":"Snippet name too long (max 80 chars)"}`},
		{"POST", "/api/refs/translate", `{"segments":[1]}`, `{"error":"segments are required"}`},
		{"POST", "/api/refs/time-index", `{"threadId":"t","offset":1.5}`, `{"error":"threadId and non-negative integer offsets required"}`},
		{"GET", "/api/refs/resolve?uri=nope", "", `{"error":"Not a reference URI: nope"}`},
		{"POST", "/api/refs/resolve", `{"uri":""}`, `{"error":"uri is required"}`},
		{"POST", "/api/refs/recipes/state", `{"threadId":"t","recipeId":"r","state":"open"}`, `{"error":"threadId, recipeId and state (dismissed|extracted) are required"}`},
	} {
		code, got, err := call(t, g, c.m, c.p, c.body)
		if err != nil || got != c.want {
			t.Errorf("%s %s: %d %s (%v), want %s", c.m, c.p, code, got, err, c.want)
		}
	}
	// Valid inputs of the validation-only routes go to Node.
	for _, c := range [][3]string{
		{"POST", "/api/refs/time-index", `{"threadId":"t"}`},
		{"GET", "/api/refs/resolve?uri=alma%3A%2F%2Fproject%2Fp", ""},
		{"POST", "/api/refs/resolve", `{"uris":[]}`},
		{"GET", "/api/refs/recent?limit=1.5", ""},
		{"POST", "/api/refs/backlink-counts", `{"uris":[1]}`},
	} {
		if _, _, err := call(t, g, c[0], c[1], c[2]); !errors.Is(err, httpx.ErrDefer) {
			t.Errorf("%s %s: err %v, want defer", c[0], c[1], err)
		}
	}
}

func TestWritesWithoutBridgeStillCommit(t *testing.T) {
	_, g, db := testService(t)
	code, got, _ := call(t, g, "PATCH", "/api/refs/snippets/s1", `{"title":"  a \n b  "}`)
	if code != 200 || got != `{"uri":"alma://snippet/s1","id":"s1","title":"a b"}` {
		t.Fatalf("rename = %d %s", code, got)
	}
	code, got, _ = call(t, g, "POST", "/api/refs/unlink", `{"fromUri":"alma://snippet/s1","toUri":"alma://project/p"}`)
	if got != `{"ok":true}` {
		t.Fatalf("unlink = %d %s", code, got)
	}
	if _, got, _ = call(t, g, "POST", "/api/refs/unlink", `{"fromUri":5,"toUri":"alma://project/p"}`); got != `{"ok":false}` {
		t.Fatalf("unlink non-string = %s", got)
	}
	if _, got, _ = call(t, g, "DELETE", "/api/refs/snippets/s1", ""); got != `{"ok":true}` {
		t.Fatalf("delete = %s", got)
	}
	if _, got, _ = call(t, g, "DELETE", "/api/refs/snippets/s1", ""); got != `{"ok":false}` {
		t.Fatalf("delete again = %s", got)
	}
	var n int
	db.QueryRow(`SELECT count(*) FROM reference_links WHERE from_uri='alma://snippet/s1' OR to_uri='alma://snippet/s1'`).Scan(&n)
	if n != 0 {
		t.Fatalf("links left: %d", n)
	}
	// open writes nothing, so a missing bridge sends it to Node.
	if _, _, err := call(t, g, "POST", "/api/refs/open", `{"uri":"alma://project/p"}`); !errors.Is(err, httpx.ErrDefer) {
		t.Fatalf("open without bridge: %v", err)
	}
	if code, got, _ := call(t, g, "POST", "/api/refs/open", `{"uri":"nope"}`); code != 400 || got != `{"error":"valid uri is required"}` {
		t.Fatalf("open nope = %d %s", code, got)
	}
	// ignore needs both clue tables; without them Node answers.
	if _, _, err := call(t, g, "POST", "/api/refs/time-clues/ignore", `{"id":"x"}`); !errors.Is(err, httpx.ErrDefer) {
		t.Fatalf("ignore without tables: %v", err)
	}
	if code, got, _ := call(t, g, "POST", "/api/refs/time-clues/ignore", `{"id":""}`); code != 400 || got != `{"error":"Clue ID required"}` {
		t.Fatalf("ignore empty = %d %s", code, got)
	}
}
