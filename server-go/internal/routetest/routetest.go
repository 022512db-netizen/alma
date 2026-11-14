// Package routetest drives a router.Registry's handlers in unit tests the
// way the server does: look the route up, read the body, call the handler.
package routetest

import (
	"database/sql"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/store"
)

// DB opens a fresh database in a temp dir and runs schema on it.
func DB(t *testing.T, schema string) *sql.DB {
	t.Helper()
	db, err := store.Open(filepath.Join(t.TempDir(), store.DBFile))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if schema != "" {
		if _, err := db.Exec(schema); err != nil {
			t.Fatal(err)
		}
	}
	return db
}

// Do sends one request (a JSON body when body is not empty) and returns
// the recorded response and the handler's error (ErrDefer: Node's turn).
func Do(t *testing.T, reg *router.Registry, method, target, body string) (*httptest.ResponseRecorder, error) {
	t.Helper()
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	rt := reg.Lookup(req)
	if rt == nil {
		t.Fatalf("no route for %s %s", method, target)
	}
	b, over, err := httpx.ReadBody(req, httpx.BodyLimit)
	if err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	return w, rt.Handler(w, req, b, over)
}

// Want is Do expecting no error and the status; it returns the parsed
// JSON body (nil when empty).
func Want(t *testing.T, reg *router.Registry, method, target, body string, status int) any {
	t.Helper()
	w, err := Do(t, reg, method, target, body)
	if err != nil {
		t.Fatalf("%s %s %s: %v", method, target, body, err)
	}
	if w.Code != status {
		t.Fatalf("%s %s %s: %d %s, want %d", method, target, body, w.Code, w.Body, status)
	}
	if w.Body.Len() == 0 {
		return nil
	}
	v, err := jsonx.Parse(w.Body.Bytes())
	if err != nil {
		t.Fatalf("%s %s: %v in %s", method, target, err, w.Body)
	}
	return v
}

// Obj is Want for an object response.
func Obj(t *testing.T, reg *router.Registry, method, target, body string, status int) *jsonx.Object {
	t.Helper()
	o, ok := jsonx.AsObject(Want(t, reg, method, target, body, status))
	if !ok {
		t.Fatalf("%s %s: not an object", method, target)
	}
	return o
}
