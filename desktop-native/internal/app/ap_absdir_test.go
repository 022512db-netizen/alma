package app

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// TestApDirTarget: a page outside the workspace reaches its own folder and
// below, never above it (Discord, Lifesign).
func TestApDirTarget(t *testing.T) {
	for _, tc := range []struct{ dir, rest, want string }{
		{"/u/x/pages", "a.html", "/u/x/pages/a.html"},
		{"/u/x/pages/", "css/s.css", "/u/x/pages/css/s.css"},
		{"/u/x/pages", "", "/u/x/pages/index.html"},
		{"/u/x/pages", "./b/c.js", "/u/x/pages/b/c.js"},
		{"/u/x/pages", "b/../c.js", ""},
		{"/u/x/pages", "../secret", ""},
		{"/u/x/pages", "a/../../secret", ""},
		{"/u/x/pages", `..\secret`, ""},
		{`C:\u\pages`, "a.html", `C:\u\pages/a.html`},
	} {
		if got := apDirTarget(tc.dir, tc.rest); got != tc.want {
			t.Errorf("apDirTarget(%q, %q) = %q, want %q", tc.dir, tc.rest, got, tc.want)
		}
	}
}

// TestApAbsPageServes: absPageURL serves the HTML from the Alma server's
// absolute-file route as text/html (that route types it octet-stream), and
// its sibling assets with their own types.
func TestApAbsPageServes(t *testing.T) {
	var asked []string
	alma := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/files-abs-binary" {
			http.NotFound(w, r)
			return
		}
		p := r.URL.Query().Get("path")
		asked = append(asked, p)
		w.Header().Set("Content-Type", "application/octet-stream")
		_, _ = io.WriteString(w, "bytes of "+p)
	}))
	defer alma.Close()
	c := api.NewClient(alma.URL)

	s := &apServer{base: "", pages: map[string]string{}, dirs: map[string]string{}, client: func() *api.Client { return c }}
	mux := http.NewServeMux()
	mux.HandleFunc("/d/", s.dir)
	srv := httptest.NewServer(mux)
	defer srv.Close()
	s.base = srv.URL

	u := s.absPageURL("/Users/me/answer-me-with-html/pages/al pha.html")
	if !strings.HasPrefix(u, srv.URL+"/d/") || !strings.HasSuffix(u, "/al%20pha.html") {
		t.Fatalf("absPageURL = %q", u)
	}
	get := func(u string) (int, string, string) {
		resp, err := http.Get(u)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, resp.Header.Get("Content-Type"), string(b)
	}
	code, ct, body := get(u)
	if code != 200 || !strings.HasPrefix(ct, "text/html") || body != "bytes of /Users/me/answer-me-with-html/pages/al pha.html" {
		t.Fatalf("page: %d %q %q", code, ct, body)
	}
	dirURL := u[:strings.LastIndex(u, "/")]
	code, ct, body = get(dirURL + "/assets/app.css")
	if code != 200 || !strings.HasPrefix(ct, "text/css") || body != "bytes of /Users/me/answer-me-with-html/pages/assets/app.css" {
		t.Fatalf("css: %d %q %q", code, ct, body)
	}
	n := len(asked)
	if code, _, _ = get(dirURL + "/%2e%2e/secret.txt"); code != http.StatusNotFound {
		t.Fatalf("escape above the folder: %d", code)
	}
	if code, _, _ = get(srv.URL + "/d/unknown/a.html"); code != http.StatusNotFound {
		t.Fatalf("unregistered folder: %d", code)
	}
	if len(asked) != n {
		t.Fatalf("refused requests reached the Alma server: %v", asked[n:])
	}
}
