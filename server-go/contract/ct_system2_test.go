//go:build contract

package contract

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
)

func TestSystemInstalledApps(t *testing.T) {
	c := newClient(t)
	// route: GET /api/system/installed-apps
	r := c.get("/api/system/installed-apps").Want(200).Obj()
	assertShape(t, "installed apps", r, obj{"supported": "bool", "apps": arr{obj{"name": "string", "path": "string"}}})
	if r["supported"] == false && len(r["apps"].([]any)) != 0 {
		t.Fatalf("unsupported platform listed apps: %v", r["apps"])
	}

	// route: GET /api/system/installed-apps/icon
	for _, q := range []string{"", "?path=", "?path=" + url.QueryEscape("/nonexistent/"+uniq("ct")+".app")} {
		r := c.get("/api/system/installed-apps/icon" + q).Want(404)
		if len(r.Body) != 0 {
			t.Fatalf("icon miss %q answered a body: %q", q, r.Body)
		}
	}
}

func TestSystemSiteIcon(t *testing.T) {
	c := newClient(t)
	// route: GET /api/system/site-icon
	// Inputs that are not an http(s) site never fetch anything.
	for _, q := range []string{"", "?url=", "?url=nope", "?url=" + url.QueryEscape("ftp://example.invalid/x")} {
		errContains(t, c.get("/api/system/site-icon"+q).Want(404), "No icon found")
	}

	// A loopback site whose page links an SVG icon.
	const svg = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16"><rect width="16" height="16" fill="#c0ffee"/></svg>`
	var mu sync.Mutex
	var paths []string
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		paths = append(paths, r.URL.Path)
		mu.Unlock()
		switch r.URL.Path {
		case "/":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Write([]byte(`<!doctype html><html><head><link rel="icon" type="image/svg+xml" href="/i.svg"></head><body>ct</body></html>`))
		case "/i.svg":
			w.Header().Set("Content-Type", "image/svg+xml")
			w.Write([]byte(svg))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(site.Close)
	r := c.get("/api/system/site-icon?url=" + url.QueryEscape(site.URL+"/")).Want(200).Obj()
	assertShape(t, "site icon", r, obj{"dataUrl": "string"})
	if !strings.HasPrefix(str(r["dataUrl"]), "data:image/svg+xml;base64,") {
		t.Fatalf("dataUrl %.80q, want an SVG data URL", r["dataUrl"])
	}
	mu.Lock()
	got := strings.Join(paths, ",")
	mu.Unlock()
	if got != "/,/i.svg" {
		t.Fatalf("site fetches %s, want the page then its icon", got)
	}
}
