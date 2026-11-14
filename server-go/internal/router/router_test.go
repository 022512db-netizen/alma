package router

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/yetone/alma/server-go/internal/httpx"
)

func TestParseGroups(t *testing.T) {
	for _, c := range []struct {
		spec          string
		settings, hea bool
	}{
		{"", true, true}, {"all", true, true}, {"ON", true, true},
		{"off", false, false}, {"none", false, false}, {"0", false, false},
		{"settings", true, false}, {" settings , health ", true, true},
		{"-settings", false, true}, {"health,-settings", false, true},
	} {
		on := ParseGroups(c.spec)
		if on("settings") != c.settings || on("health") != c.hea {
			t.Errorf("ParseGroups(%q): settings=%v health=%v", c.spec, on("settings"), on("health"))
		}
	}
}

func TestLookupLikeExpress(t *testing.T) {
	g := New("-off")
	h := func(http.ResponseWriter, *http.Request, []byte, bool) error { return nil }
	g.Handle(http.MethodGet, "/api/settings", "settings", false, h)
	g.Handle(http.MethodPut, "/api/settings", "settings", true, h)
	g.Handle(http.MethodGet, "/api/off", "off", false, h)

	for _, c := range []struct {
		method, target string
		hit            bool
	}{
		{"GET", "/api/settings", true},
		{"GET", "/API/Settings/", true}, // case-insensitive, optional trailing slash
		{"HEAD", "/api/settings", true}, // GET routes answer HEAD
		{"GET", "/api/settings?x=1", true},
		{"PUT", "/api/settings", true},
		{"POST", "/api/settings", false},
		{"GET", "/api/settings/x", false},
		{"GET", "/api/off", false}, // group switched off
		{"GET", "/api/settings%2F", false},
	} {
		got := g.Lookup(httptest.NewRequest(c.method, c.target, nil)) != nil
		if got != c.hit {
			t.Errorf("%s %s: hit=%v, want %v", c.method, c.target, got, c.hit)
		}
	}
}

func TestPatternRoutes(t *testing.T) {
	g := New("")
	var got []string
	mk := func(tag string, names ...string) Handler {
		return func(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
			s := tag
			for _, n := range names {
				s += " " + n + "=" + Param(r, n)
			}
			got = append(got, s)
			return nil
		}
	}
	g.Handle(http.MethodGet, "/api/workspaces", "ws", false, mk("list"))
	g.Handle(http.MethodGet, "/api/workspaces/:id/files", "ws", false, mk("tree", "id"))
	g.Handle(http.MethodGet, "/api/workspaces/:id/files/{*filePath}", "ws", false, mk("file", "id", "filePath"))
	g.Handle(http.MethodGet, "/api/workspaces/:id/git/commit/:hash", "ws", false, mk("commit", "id", "hash"))
	g.Handle(http.MethodGet, "/api/workspaces/:id", "ws", false, mk("one", "id"))
	cases := map[string]string{
		"/api/workspaces":                     "list",
		"/api/workspaces/abc":                 "one id=abc",
		"/api/workspaces/abc/":                "one id=abc",
		"/API/Workspaces/a%20b":               "one id=a b",
		"/api/workspaces/w/files":             "tree id=w",
		"/api/workspaces/w/files/a/b%2Fc.txt": "file id=w filePath=a/b/c.txt",
		"/api/workspaces/w/git/commit/deadbe": "commit id=w hash=deadbe",
	}
	for p, want := range cases {
		got = nil
		req := httptest.NewRequest(http.MethodGet, p, nil)
		rt := g.Lookup(req)
		if rt == nil {
			t.Fatalf("%s: no route", p)
		}
		if err := rt.Handler(httptest.NewRecorder(), req, nil, false); err != nil {
			t.Fatal(err)
		}
		if len(got) != 1 || got[0] != want {
			t.Errorf("%s: got %v, want %q", p, got, want)
		}
	}
	for _, p := range []string{"/api/workspaces/w/files/", "/api/workspaces/w/x/y", "/api/workspaces//files"} {
		req := httptest.NewRequest(http.MethodGet, p, nil)
		if rt := g.Lookup(req); rt != nil && p != "/api/workspaces/w/files/" {
			t.Errorf("%s: matched %s", p, rt.Path)
		}
	}
	// A parameter that does not decode goes to Node (Express answers 400).
	req := httptest.NewRequest(http.MethodGet, "/api/workspaces/%E0%A4%41", nil)
	if rt := g.Lookup(req); rt == nil || rt.Handler(httptest.NewRecorder(), req, nil, false) != httpx.ErrDefer {
		t.Error("undecodable param should defer")
	}
	// HEAD falls back to GET; a switched-off group is Node's.
	if g.Lookup(httptest.NewRequest(http.MethodHead, "/api/workspaces/x", nil)) == nil {
		t.Error("HEAD fallback")
	}
	g2 := New("-ws")
	g2.Handle(http.MethodGet, "/api/workspaces/:id", "ws", false, mk("one", "id"))
	if g2.Lookup(httptest.NewRequest(http.MethodGet, "/api/workspaces/x", nil)) != nil {
		t.Error("kill switch")
	}
}

func TestLookupParamsCRUD(t *testing.T) {
	g := New("-off")
	var got string
	h := func(_ http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
		got = Param(r, "id") + Param(r, "name")
		return nil
	}
	g.Handle(http.MethodPut, "/api/prompts/reorder", "p", true, func(http.ResponseWriter, *http.Request, []byte, bool) error {
		got = "reorder"
		return nil
	})
	g.Handle(http.MethodPut, "/api/prompts/:id", "p", true, h)
	g.Handle(http.MethodGet, "/api/people/:name/avatar", "p", false, h)
	g.Handle(http.MethodGet, "/api/off/:id", "off", false, h)

	for _, c := range []struct {
		method, target, want string
		hit                  bool
	}{
		{"PUT", "/api/prompts/reorder", "reorder", true},
		{"PUT", "/api/prompts/abc", "abc", true},
		{"PUT", "/API/Prompts/AbC/", "AbC", true},
		{"PUT", "/api/prompts/a%2Fb", "a/b", true},
		{"PUT", "/api/prompts/", "", false},
		{"PUT", "/api/prompts/a/b", "", false},
		{"GET", "/api/prompts/abc", "", false},
		{"HEAD", "/api/people/bob/avatar", "bob", true},
		{"GET", "/api/people/b%C3%B6b/avatar", "böb", true},
		{"GET", "/api/off/1", "", false},
	} {
		got = ""
		r := httptest.NewRequest(c.method, c.target, nil)
		rt := g.Lookup(r)
		if (rt != nil) != c.hit {
			t.Errorf("%s %s: hit=%v, want %v", c.method, c.target, rt != nil, c.hit)
			continue
		}
		if rt == nil {
			continue
		}
		if err := rt.Handler(httptest.NewRecorder(), r, nil, false); err != nil || got != c.want {
			t.Errorf("%s %s: got %q err=%v, want %q", c.method, c.target, got, err, c.want)
		}
	}
	r := httptest.NewRequest("PUT", "/api/prompts/%25FF", nil)
	r.URL.RawPath, r.URL.Path = "/api/prompts/%FF", "/api/prompts/\xff"
	if rt := g.Lookup(r); rt == nil || rt.Handler(httptest.NewRecorder(), r, nil, false) != httpx.ErrDefer {
		t.Error("invalid UTF-8 param should defer")
	}
}
