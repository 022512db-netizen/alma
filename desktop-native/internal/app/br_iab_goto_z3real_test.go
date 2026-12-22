//go:build z3real

package app

import (
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
)

// TestZ3RealIabGoto: `alma iab goto` on a real engine. A refused connection
// is an error with the reason, at once; a page that answers, a 404 with a
// page of its own included, is a success, also right after the failure in
// the same tab, and an address without a scheme opens (Discord: fan).
func TestZ3RealIabGoto(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		if r.URL.Path == "/missing" {
			w.WriteHeader(404)
		}
		fmt.Fprintf(w, "<!doctype html><title>page %s</title>hello", r.URL.Path)
	}))
	defer srv.Close()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	dead := "http://" + l.Addr().String() + "/"
	l.Close()

	a := New()
	a.win = z3RealWin
	done := make(chan struct{})
	z3RealWin.Update(func() { a.bpS().sessions[""] = mygo.NewEphemeralSession(); close(done) })
	<-done

	for i, c := range []struct{ u, title, fail string }{
		{dead, "", "The page failed to load (" + dead + ")"}, // the tab's first page
		{srv.URL + "/a", "page /a", ""},
		{dead, "", "The page failed to load (" + dead + ")"},
		{srv.URL + "/missing", "page /missing", ""},
		{strings.TrimPrefix(srv.URL, "http://") + "/bare", "page /bare", ""},
	} {
		start := time.Now()
		code, out := a.brIabNavigate("", c.u, "")
		m, _ := out.(map[string]any)
		t.Logf("%d %s: %d %v in %v", i, c.u, code, m, time.Since(start).Round(time.Millisecond))
		if c.fail != "" {
			if msg, _ := m["error"].(string); code != 500 || !strings.HasPrefix(msg, c.fail) || time.Since(start) > 10*time.Second {
				t.Errorf("%d %s: %d %v", i, c.u, code, m)
			}
			continue
		}
		if code != 200 || m["title"] != c.title {
			t.Errorf("%d %s: %d %v, want the title %q", i, c.u, code, m, c.title)
		}
	}
}
