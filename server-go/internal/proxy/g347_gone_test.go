package proxy

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

// G347: a request whose client has gone wakes nothing and reaches nothing.
func TestG347ClientGone(t *testing.T) {
	asked := 0
	p := New(func() string { asked++; return "127.0.0.1:1" }, func(context.Context) error {
		t.Fatal("waited for Node")
		return nil
	})
	p.Demand = func(*http.Request) { t.Fatal("demanded Node") }
	p.Track = func(*http.Request) func() { t.Fatal("tracked"); return nil }
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	rec := httptest.NewRecorder()
	p.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/workspaces", nil).WithContext(ctx))
	if asked != 0 || rec.Body.Len() != 0 {
		t.Fatalf("forwarded: %d %q", asked, rec.Body.String())
	}
}
