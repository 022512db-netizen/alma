package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

// The registry falls back to its mirror when the first URL fails
// (yetone/alma-releases#964), and to the first error when all do.
func TestPLRegistryMirror(t *testing.T) {
	var hits []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits = append(hits, r.URL.Path)
		switch r.URL.Path {
		case "/down":
			w.WriteHeader(http.StatusBadGateway)
		case "/portal":
			w.Write([]byte("<html>sign in</html>"))
		case "/mirror":
			if r.Header.Get("Cache-Control") != "no-store" {
				t.Errorf("cache-control %q", r.Header.Get("Cache-Control"))
			}
			w.Write([]byte(`{"plugins":[{"id":"hello-world","name":"Hello World","version":"1.0.1"}]}`))
		}
	}))
	defer srv.Close()
	old := PLRegistryURLs
	t.Cleanup(func() { PLRegistryURLs = old })

	PLRegistryURLs = []string{srv.URL + "/down", srv.URL + "/portal", srv.URL + "/mirror"}
	list, err := PLRegistry(context.Background(), srv.Client())
	if err != nil || len(list) != 1 || list[0].ID != "hello-world" || len(hits) != 3 {
		t.Fatalf("list %+v err %v hits %v", list, err, hits)
	}

	PLRegistryURLs = []string{srv.URL + "/down", srv.URL + "/portal"}
	if _, err := PLRegistry(context.Background(), nil); err == nil || err.Error() != "Failed to fetch marketplace registry" {
		t.Fatalf("all down: %v", err)
	}
}
