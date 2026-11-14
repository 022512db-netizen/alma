package threadbriefs

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
)

type b50Fake struct {
	threads  map[string]bool
	projects map[string]string // path → id
	cards    map[string]string // id → card|name
	linked   []string          // tid→ws
	sent     []string          // broadcast types
}

func setupB50(t *testing.T) (*sql.DB, *router.Registry, *b50Fake) {
	db := routetest.DB(t, schema)
	f := &b50Fake{threads: map[string]bool{"t1": true, "t2": true}, projects: map[string]string{}, cards: map[string]string{}}
	reg := router.New("")
	(&Service{
		DB: func() *sql.DB { return db },
		ThreadSync: func(_ context.Context, typ string, _ any) error {
			f.sent = append(f.sent, typ)
			return nil
		},
		Accept: &AcceptHooks{
			ThreadExists: func(_ context.Context, id string) (bool, error) { return f.threads[id], nil },
			ProjectAt: func(_ context.Context, loc, name string) (string, error) {
				if id, ok := f.projects[loc]; ok {
					return id, nil
				}
				id := "ws-" + name
				f.projects[loc] = id
				return id, nil
			},
			ConfirmCard: func(_ context.Context, id, card, name string) error {
				if id == "gone" {
					return httpx.ErrDefer
				}
				f.cards[id] = card + "|" + name
				return nil
			},
			LinkThread: func(_ context.Context, id, ws string) (*jsonx.Object, error) {
				f.linked = append(f.linked, id+"→"+ws)
				o := jsonx.NewObject()
				o.Set("id", id)
				return o, nil
			},
		},
	}).Register(reg)
	return db, reg, f
}

func b50Row(t *testing.T, db *sql.DB, id string) string {
	t.Helper()
	var kind, threads, draft, status, sig, updated string
	var ws sql.NullString
	if err := db.QueryRow(`SELECT kind, workspace_id, thread_ids, draft, status, signature, updated_at FROM project_suggestions WHERE id = ?`, id).
		Scan(&kind, &ws, &threads, &draft, &status, &sig, &updated); err != nil {
		t.Fatal(err)
	}
	if updated == "u" || len(updated) != 24 {
		t.Fatalf("updated_at %q", updated)
	}
	return strings.Join([]string{kind, ws.String, threads, draft, status, sig}, " ")
}

func TestB50Dismiss(t *testing.T) {
	db, reg, f := setupB50(t)
	exec(t, db, `INSERT INTO project_suggestions VALUES ('s1', 'other', NULL, ' [ "t1" ] ', '{"name":"n", "x":1.50}', 'r', 'open', 'sig', 'c', 'u')`)
	exec(t, db, `INSERT INTO project_suggestions VALUES ('s2', 'create', NULL, '[]', '{}', 'r', 'accepted', 'sig', 'c', 'u')`)
	exec(t, db, `INSERT INTO project_suggestions VALUES ('s3', 'create', NULL, '[]', '{}', 'r', 'open', 'sig', X'63', 'u')`)

	routetest.Want(t, reg, "POST", "/api/project-suggestions/none/dismiss", "", 404)
	routetest.Want(t, reg, "POST", "/api/project-suggestions/s2/dismiss", "", 409)
	o := routetest.Obj(t, reg, "POST", "/api/project-suggestions/s1/dismiss", `{}`, 200)
	o.Delete("updatedAt")
	if got := jsonx.MarshalString(o); got != `{"id":"s1","kind":"create","workspaceId":null,"threadIds":["t1"],"draft":{"name":"n","x":1.5},"reason":"r","status":"dismissed","createdAt":"c"}` {
		t.Fatalf("got %s", got)
	}
	if got := b50Row(t, db, "s1"); got != `create  ["t1"] {"name":"n","x":1.5} dismissed sig` {
		t.Fatalf("row %s", got)
	}
	if strings.Join(f.sent, ",") != "project_suggestion_updated" {
		t.Fatalf("sent %v", f.sent)
	}
	for _, c := range []struct{ id, body string }{{"s3", ""}, {"s1", `[1]`}, {"s1", `{bad`}} {
		if _, err := routetest.Do(t, reg, "POST", "/api/project-suggestions/"+c.id+"/dismiss", c.body); !errors.Is(err, httpx.ErrDefer) {
			t.Fatalf("%s %s: %v", c.id, c.body, err)
		}
	}
}

func TestB50Accept(t *testing.T) {
	db, reg, f := setupB50(t)
	loc := filepath.Join(t.TempDir(), "proj")
	exec(t, db, `INSERT INTO project_suggestions VALUES ('c', 'create', NULL, '["t1","gone","t2"]', ?, 'r', 'open', 'sig', 'c0', 'u')`,
		`{"name":"Draft","brief":"db","focus":"df","threads":[],"conclusions":[],"location":`+jsonx.MarshalString(loc)+`}`)
	exec(t, db, `INSERT INTO project_suggestions VALUES ('l', 'link', 'w9', '["t2"]', '{"name":"L","brief":"b","focus":"f"}', 'r', 'open', 'sig', 'c0', 'u')`)
	exec(t, db, `INSERT INTO project_suggestions VALUES ('none', 'link', 'w9', '["gone"]', '{"name":"L","brief":"b","focus":"f"}', 'r', 'open', 'sig', 'c0', 'u')`)
	exec(t, db, `INSERT INTO project_suggestions VALUES ('noloc', 'create', NULL, '["t1"]', '{"name":"L","brief":"b","focus":"f","location":""}', 'r', 'open', 'sig', 'c0', 'u')`)

	routetest.Want(t, reg, "POST", "/api/project-suggestions/missing/accept", "", 409)
	routetest.Want(t, reg, "POST", "/api/project-suggestions/none/accept", "", 409)
	routetest.Want(t, reg, "POST", "/api/project-suggestions/noloc/accept", "", 409)
	if len(f.sent) != 0 {
		t.Fatalf("sent %v", f.sent)
	}

	o := routetest.Obj(t, reg, "POST", "/api/project-suggestions/c/accept", `{"name":"  Mine  ","threadIds":[]}`, 200)
	if got := jsonx.MarshalString(o); got != `{"workspaceId":"ws-Mine","linkedThreadIds":["t1","t2"]}` {
		t.Fatalf("got %s", got)
	}
	card := f.cards["ws-Mine"]
	if !strings.HasPrefix(card, `{"brief":"db","focus":"df","resume":[],"updatedAt":"`) || !strings.HasSuffix(card, `"}|Mine`) {
		t.Fatalf("card %s", card)
	}
	if strings.Join(f.linked, ",") != "t1→ws-Mine,t2→ws-Mine" {
		t.Fatalf("linked %v", f.linked)
	}
	if got := b50Row(t, db, "c"); got != `create ws-Mine ["t1","t2"] {"name":"Draft","brief":"db","focus":"df","threads":[],"conclusions":[],"location":`+jsonx.MarshalString(loc)+`} accepted sig` {
		t.Fatalf("row %s", got)
	}
	if strings.Join(f.sent, ",") != "thread_updated,thread_updated,project_suggestion_updated,workspaces_updated" {
		t.Fatalf("sent %v", f.sent)
	}
	routetest.Want(t, reg, "POST", "/api/project-suggestions/c/accept", "", 409) // already accepted

	f.sent, f.linked = nil, nil
	o = routetest.Obj(t, reg, "POST", "/api/project-suggestions/l/accept", `{"threadIds":["t1"],"brief":"new"}`, 200)
	if got := jsonx.MarshalString(o); got != `{"workspaceId":"w9","linkedThreadIds":["t1"]}` {
		t.Fatalf("got %s", got)
	}
	if card := f.cards["w9"]; !strings.HasPrefix(card, `{"brief":"new","focus":"f",`) || !strings.HasSuffix(card, "|L") {
		t.Fatalf("card %s", card)
	}

	// Defers, each before anything is written.
	exec(t, db, `INSERT INTO project_suggestions VALUES ('gone', 'link', 'gone', '["t1"]', '{"name":"L","brief":"b","focus":"f"}', 'r', 'open', 'sig', 'c0', 'u')`)
	exec(t, db, `INSERT INTO project_suggestions VALUES ('rel', 'create', NULL, '["t1"]', '{"name":"L","brief":"b","focus":"f","location":"rel/dir"}', 'r', 'open', 'sig', 'c0', 'u')`)
	exec(t, db, `INSERT INTO project_suggestions VALUES ('nod', 'link', 'w9', '["t1"]', '[]', 'r', 'open', 'sig', 'c0', 'u')`)
	exec(t, db, `INSERT INTO project_suggestions VALUES ('numname', 'link', 'w9', '["t1"]', '{"name":1,"brief":"b","focus":"f"}', 'r', 'open', 'sig', 'c0', 'u')`)
	exec(t, db, `INSERT INTO project_suggestions VALUES ('badids', 'link', 'w9', '"t1"', '{"name":"L","brief":"b","focus":"f"}', 'r', 'open', 'sig', 'c0', 'u')`)
	f.sent = nil
	for _, c := range []struct{ id, body string }{
		{"gone", ""}, {"rel", ""}, {"nod", ""}, {"numname", ""}, {"badids", ""},
		{"l2", ""}, {"numname", `{"threadIds":[1]}`}, {"numname", `{"name":"` + strings.Repeat("a", 119) + `😀"}`},
	} {
		if c.id == "l2" {
			exec(t, db, `INSERT INTO project_suggestions VALUES ('l2', 'link', 'w9', '["t1"]', '{"name":"L","brief":"b","focus":"f"}', 'r', 'open', 'sig', 'c0', 'u')`)
			s := &Service{DB: func() *sql.DB { return db }, ThreadSync: func(context.Context, string, any) error { return nil }}
			r2 := router.New("")
			s.Register(r2)
			if _, err := routetest.Do(t, r2, "POST", "/api/project-suggestions/l2/accept", ""); !errors.Is(err, httpx.ErrDefer) {
				t.Fatalf("no hooks: %v", err)
			}
			continue
		}
		if _, err := routetest.Do(t, reg, "POST", "/api/project-suggestions/"+c.id+"/accept", c.body); !errors.Is(err, httpx.ErrDefer) {
			t.Fatalf("%s %s: %v", c.id, c.body, err)
		}
	}
	if len(f.sent) != 0 {
		t.Fatalf("a defer broadcast %v", f.sent)
	}
}
