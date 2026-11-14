package secrets

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
)

func setupB52(t *testing.T) (*sql.DB, *router.Registry, *int) {
	t.Helper()
	db := routetest.DB(t, `CREATE TABLE secrets (name TEXT PRIMARY KEY, encrypted_value TEXT NOT NULL, note TEXT, env INTEGER NOT NULL DEFAULT 1, created_at TEXT NOT NULL, updated_at TEXT NOT NULL);
		INSERT INTO secrets VALUES ('GH', 'enc:xyz', 'n', 1, 'c', 'u'), ('PLAIN', 'plain:eA==', NULL, 0, 'c2', 'u2')`)
	drops := 0
	reg := router.New("")
	RegisterWrites(reg, func() *sql.DB { return db }, func(context.Context) error { drops++; return nil })
	return db, reg, &drops
}

func meta(t *testing.T, v any) string {
	t.Helper()
	o := v.(*jsonx.Object)
	s, _ := jsonx.AsObject(o.Val("secret"))
	if up, _ := s.Val("updatedAt").(string); len(up) != 24 {
		t.Fatalf("updatedAt %q", up)
	}
	s = s.Clone()
	s.Delete("updatedAt")
	return jsonx.MarshalString(s)
}

func TestB52Post(t *testing.T) {
	db, reg, drops := setupB52(t)
	for body, want := range map[string]string{
		`{}`:                          "name is required",
		`{"name":""}`:                 "name is required",
		`{"name":5,"value":"x"}`:      "name is required",
		`{"name":"GH","value":5}`:     "value must be a string",
		`{"name":"GH","value":null}`:  "value must be a string",
		`{"name":"NONE","note":"x"}`:  "No secret named NONE",
		`{"name":"lower","value":""}`: "No secret named lower", // updateMeta does not validate the name
	} {
		o := routetest.Obj(t, reg, "POST", "/api/secrets", body, 400)
		if o.Val("error") != want {
			t.Errorf("%s: %v", body, o.Val("error"))
		}
	}
	if *drops != 0 {
		t.Fatalf("drops %d", *drops)
	}

	if got := meta(t, routetest.Want(t, reg, "POST", "/api/secrets", `{"name":"GH","note":null,"env":false}`, 200)); got != `{"name":"GH","note":null,"env":false,"createdAt":"c","encrypted":true}` {
		t.Fatalf("got %s", got)
	}
	// An empty value is a metadata update; a note that is not a string or null and an env that is not a boolean are kept.
	if got := meta(t, routetest.Want(t, reg, "POST", "/api/secrets", `{"name":"GH","value":"","note":"n2","env":1}`, 200)); got != `{"name":"GH","note":"n2","env":false,"createdAt":"c","encrypted":true}` {
		t.Fatalf("got %s", got)
	}
	if got := meta(t, routetest.Want(t, reg, "POST", "/api/secrets", `{"name":"PLAIN","note":7,"env":true}`, 200)); got != `{"name":"PLAIN","note":null,"env":true,"createdAt":"c2","encrypted":false}` {
		t.Fatalf("got %s", got)
	}
	var enc string
	var env int
	if err := db.QueryRow(`SELECT encrypted_value, env FROM secrets WHERE name = 'GH'`).Scan(&enc, &env); err != nil || enc != "enc:xyz" || env != 0 {
		t.Fatalf("row %q %d %v", enc, env, err)
	}
	if *drops != 3 {
		t.Fatalf("drops %d", *drops)
	}

	for _, body := range []string{`{"name":"GH","value":"new"}`, `[1]`, `{bad`, `{"name":"GH","note":"\ud800"}`, ``} {
		if _, err := routetest.Do(t, reg, "POST", "/api/secrets", body); !errors.Is(err, httpx.ErrDefer) {
			t.Fatalf("%q: %v", body, err)
		}
	}
}

func TestB52Delete(t *testing.T) {
	db, reg, drops := setupB52(t)
	if o := routetest.Obj(t, reg, "DELETE", "/api/secrets/GH", "", 200); jsonx.MarshalString(o) != `{"removed":true}` {
		t.Fatalf("got %s", jsonx.MarshalString(o))
	}
	if o := routetest.Obj(t, reg, "DELETE", "/api/secrets/GH", "", 404); o.Val("error") != "No secret named GH" {
		t.Fatalf("got %v", o.Val("error"))
	}
	var n int
	db.QueryRow(`SELECT COUNT(*) FROM secrets`).Scan(&n)
	if n != 1 || *drops != 2 {
		t.Fatalf("rows %d drops %d", n, *drops)
	}
	if _, err := routetest.Do(t, reg, "DELETE", "/api/secrets/%FF", ""); !errors.Is(err, httpx.ErrDefer) {
		t.Fatalf("invalid utf-8: %v", err)
	}
	r2 := router.New("")
	RegisterWrites(r2, func() *sql.DB { return db }, nil)
	if _, err := routetest.Do(t, r2, "DELETE", "/api/secrets/PLAIN", ""); !errors.Is(err, httpx.ErrDefer) {
		t.Fatalf("no bridge: %v", err)
	}
}
