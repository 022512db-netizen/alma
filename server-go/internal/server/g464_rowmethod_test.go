package server

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/alma/server-go/internal/nodechild"
)

// G464: a request Node has a route for only in another method, or under a
// mount that only calls next(), falls to the catch-all's 404 in Go.
func TestG464RowMethod(t *testing.T) {
	plugins := filepath.Join(t.TempDir(), "plugins")
	if err := os.MkdirAll(plugins, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ALMA_USER_DATA_DIR", t.TempDir())
	t.Setenv("ALMA_PLUGINS_DIR", plugins)
	s := &Server{Child: nodechild.New(nodechild.Config{Lazy: true}),
		nodeEnv: []string{"ALMA_VERSION=0.0.1", "ALMA_WEB_DIR=" + t.TempDir()}}
	serve := func(method, target string) (*httptest.ResponseRecorder, bool) {
		w := httptest.NewRecorder()
		return w, s.nodeUnknownRoute(w, httptest.NewRequest(method, target, nil))
	}
	// app.post only: a GET is the catch-all's (Express 5 router).
	w, ok := serve("GET", "/api/workspaces/w1/git/rebase")
	if !ok || w.Code != 404 || w.Body.String() != `{"error":"Route not found","path":"/api/workspaces/w1/git/rebase"}` {
		t.Fatal(ok, w.Code, w.Body.String())
	}
	if _, ok := serve("GET", "/api/workspaces/w1/no-such-leaf"); !ok {
		t.Fatal("the workspace mount only calls next()")
	}
	for _, c := range [][2]string{
		{"POST", "/api/workspaces/w1/git/rebase"}, // its own method
		{"GET", "/api/workspaces/w1/git/rebase/status"},
		{"HEAD", "/api/workspaces/w1/git/rebase/status"},     // app.get takes HEAD
		{"DELETE", "/api/gallery/cache/x.png"},               // a mount answers every method
		{"PUT", "/api/iab/x"},                                // app.all
		{"PATCH", "/api/herdr/computers/0123456789abcdef/x"}, // a regexp row
	} {
		if _, ok := serve(c[0], c[1]); ok {
			t.Fatalf("%s %s answered in Go", c[0], c[1])
		}
	}
	if rowTakesMethod("POST", "GET") || !rowTakesMethod("GET", "HEAD") || rowTakesMethod("HEAD", "GET") || !rowTakesMethod("USE", "DELETE") {
		t.Fatal("rowTakesMethod")
	}
	m := nodeRoutes()
	if len(m.methods) != len(m.http) {
		t.Fatal(len(m.methods), len(m.http))
	}
}
