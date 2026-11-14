package prompts

import (
	"database/sql"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
)

type rig struct {
	db  *sql.DB
	reg *router.Registry
}

func newRig(t *testing.T) *rig {
	db := routetest.DB(t, `CREATE TABLE prompts (id TEXT PRIMARY KEY, name TEXT NOT NULL, content TEXT NOT NULL, sort_order INTEGER NOT NULL DEFAULT 0, created_at TEXT NOT NULL, updated_at TEXT NOT NULL);
		CREATE TABLE reference_links (from_uri TEXT, to_uri TEXT, source TEXT)`)
	reg := router.New("")
	Register(reg, func() *sql.DB { return db })
	return &rig{db: db, reg: reg}
}

func (g *rig) do(t *testing.T, method, target, body string) (*httptest.ResponseRecorder, error) {
	t.Helper()
	return routetest.Do(t, g.reg, method, target, body)
}

func (g *rig) want(t *testing.T, method, target, body string, status int) any {
	t.Helper()
	return routetest.Want(t, g.reg, method, target, body, status)
}

func (g *rig) refs(t *testing.T) int {
	var n int
	g.db.QueryRow(`SELECT count(*) FROM reference_links`).Scan(&n)
	return n
}

func TestPromptsFlow(t *testing.T) {
	g := newRig(t)
	g.want(t, "POST", "/api/prompts", `{"name":"a"}`, 400)
	a := g.want(t, "POST", "/api/prompts", `{"name":"a","content":"x"}`, 201).(*jsonx.Object)
	if strings.Join(a.Keys(), ",") != "id,name,content,sortOrder,createdAt,updatedAt" || a.Val("sortOrder") != 0.0 || a.Val("createdAt") != a.Val("updatedAt") {
		t.Fatalf("created = %s", jsonx.Marshal(a))
	}
	if e := g.want(t, "POST", "/api/prompts", `{"name":"a","content":"y"}`, 400).(*jsonx.Object); e.Val("error") != "A prompt with this name already exists" {
		t.Fatalf("dup = %v", e.Val("error"))
	}
	b := g.want(t, "POST", "/api/prompts", `{"name":"b","content":"y"}`, 201).(*jsonx.Object)
	if b.Val("sortOrder") != 1.0 {
		t.Fatalf("second sortOrder = %v", b.Val("sortOrder"))
	}
	bid := b.Val("id").(string)

	// Reorder, then the list follows sort_order.
	g.want(t, "PUT", "/api/prompts/reorder", `{"orderedIds":["`+bid+`","`+a.Val("id").(string)+`","ghost"]}`, 200)
	list := g.want(t, "GET", "/api/prompts", "", 200).([]any)
	if len(list) != 2 || list[0].(*jsonx.Object).Val("id") != bid {
		t.Fatalf("list = %s", jsonx.Marshal(list))
	}
	g.want(t, "PUT", "/api/prompts/reorder", `{"orderedIds":{}}`, 400)

	// Update: a rename onto a's name is refused, even before the 404.
	g.want(t, "PUT", "/api/prompts/"+bid, `{"name":"a"}`, 400)
	g.want(t, "PUT", "/api/prompts/nope", `{"name":"a"}`, 400)
	g.want(t, "PUT", "/api/prompts/nope", `{"content":"z"}`, 404)
	u := g.want(t, "PUT", "/api/prompts/"+bid, `{"content":"z","bogus":1}`, 200).(*jsonx.Object)
	if u.Val("content") != "z" || u.Val("name") != "b" {
		t.Fatalf("updated = %s", jsonx.Marshal(u))
	}

	// Content with an inline reference needs Node's extractor.
	for _, c := range []struct{ method, target, body string }{
		{"POST", "/api/prompts", `{"name":"r","content":"see @[x](alma://thread/1)"}`},
		{"PUT", "/api/prompts/" + bid, `{"content":"see @[x](alma://thread/1)"}`},
		{"PUT", "/api/prompts/" + bid, `{"id":"other"}`},
		{"PUT", "/api/prompts/" + bid, `{"sortOrder":true}`},
		{"POST", "/api/prompts", `{"name":1,"content":"x"}`},
	} {
		if _, err := g.do(t, c.method, c.target, c.body); !errors.Is(err, httpx.ErrDefer) {
			t.Errorf("%s %s %s: %v, want defer", c.method, c.target, c.body, err)
		}
	}

	// Body references are cleared on write; all edges on delete.
	g.db.Exec(`INSERT INTO reference_links VALUES ('alma://prompt/` + bid + `', 'x', 'body'), ('y', 'alma://prompt/` + bid + `', 'manual'), ('alma://prompt/` + bid + `', 'z', 'manual')`)
	g.want(t, "PUT", "/api/prompts/"+bid, `{"content":"w"}`, 200)
	if n := g.refs(t); n != 2 {
		t.Fatalf("refs after update = %d, want 2", n)
	}
	if g.want(t, "DELETE", "/api/prompts/"+bid, "", 204) != nil {
		t.Fatal("204 with a body")
	}
	if n := g.refs(t); n != 0 {
		t.Fatalf("refs after delete = %d", n)
	}
	g.want(t, "DELETE", "/api/prompts/"+bid, "", 404)
	g.want(t, "GET", "/api/prompts/"+bid, "", 404)
}

func TestPromptsDeferWithoutDB(t *testing.T) {
	reg := router.New("")
	Register(reg, func() *sql.DB { return nil })
	req := httptest.NewRequest(http.MethodGet, "/api/prompts", nil)
	if err := reg.Lookup(req).Handler(httptest.NewRecorder(), req, nil, false); !errors.Is(err, httpx.ErrDefer) {
		t.Fatalf("err = %v", err)
	}
}
