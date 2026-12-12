package server

import (
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/herdr"
)

func g401Req(method, target, ctype, body string) (*http.Request, []byte) {
	var r *http.Request
	if body == "" {
		r = httptest.NewRequest(method, target, nil)
	} else {
		r = httptest.NewRequest(method, target, strings.NewReader(body))
		r.Header.Set("Content-Type", ctype)
	}
	return r, []byte(body)
}

func TestG401HerdrDeferAnswersNodesNotFound(t *testing.T) {
	s := &Server{herdrRT: &herdr.Runtime{}}
	for _, c := range []struct {
		method, target, ctype, body string
	}{
		{"GET", "/api/herdr/files?pane=p1&showHiddenFiles=true&dir=", "", ""},
		{"GET", "/api/herdr/landed", "", ""},
		{"HEAD", "/api/herdr/image/abc.png", "", ""},
		{"GET", "/api/herdr/chat/turns?pane=p1", "", ""},
		{"GET", "/api/herdr/ongoing", "", ""},
		{"POST", "/api/herdr/archive", "application/json; charset=utf-8", `{"pane":"p1"}`},
		{"PUT", "/api/herdr/live-activity", "application/json", ` [1]`},
	} {
		r, body := g401Req(c.method, c.target, c.ctype, c.body)
		w := httptest.NewRecorder()
		if !s.herdrDeferNotFound(w, r, body, false) {
			t.Fatalf("%s %s: left to Node", c.method, c.target)
		}
		if w.Code != http.StatusNotFound {
			t.Fatalf("%s %s: status %d", c.method, c.target, w.Code)
		}
		if c.method != "HEAD" && strings.TrimSpace(w.Body.String()) != `{"error":"Route not found","path":"`+c.target+`"}` {
			t.Fatalf("%s %s: body %s", c.method, c.target, w.Body.String())
		}
	}
}

func TestG401LeavesNodesOwnRoutes(t *testing.T) {
	s := &Server{herdrRT: &herdr.Runtime{}}
	for _, c := range []struct {
		method, target, ctype, body string
	}{
		{"GET", "/api/herdr/computers", "", ""},
		{"GET", "/api/herdr/swarms", "", ""},
		{"GET", "/api/herdr/Swarm/read?id=1", "", ""},
		{"POST", "/api/herdr/swarm/post", "application/json", `{"id":"1"}`},
		{"GET", "/api/herdr-remote/x/api/herdr/files", "", ""},
		{"GET", "/api/herdr/files/%2e%2e/x", "", ""},
		{"OPTIONS", "/api/herdr/files", "", ""},
		{"POST", "/api/herdr/archive", "application/json", `{"pane":`},     // express.json's 400
		{"POST", "/api/herdr/archive", "application/json", `"p1"`},         // strict: not an object
		{"POST", "/api/herdr/upload", "application/octet-stream", "bytes"}, // not a JSON body
		{"POST", "/api/herdr/archive", "application/json; charset=latin1", `{}`},
	} {
		r, body := g401Req(c.method, c.target, c.ctype, c.body)
		w := httptest.NewRecorder()
		if s.herdrDeferNotFound(w, r, body, false) {
			t.Fatalf("%s %s: answered %d, want Node's", c.method, c.target, w.Code)
		}
	}
	// An overlong body, or a body not read: Node's.
	r, body := g401Req("POST", "/api/herdr/archive", "application/json", `{}`)
	if s.herdrDeferNotFound(httptest.NewRecorder(), r, body, true) || s.herdrDeferNotFound(httptest.NewRecorder(), r, nil, false) {
		t.Fatal("body Go did not read whole was answered")
	}
	// herdr on Node (ALMA_GO_HERDR=0): Node has the routes.
	r, _ = g401Req("GET", "/api/herdr/files?dir=", "", "")
	if (&Server{}).herdrDeferNotFound(httptest.NewRecorder(), r, nil, false) {
		t.Fatal("answered while Node runs herdr")
	}
}

// The routes Go treats as registerHerdrRoutes' are the ones index.ts
// mounts there; computers.ts and swarm/routes.ts mount theirs outside it.
func TestG401HerdrRoutesMirrorNode(t *testing.T) {
	read := func(p string) string {
		b, err := os.ReadFile("../../../electron/" + p)
		if err != nil {
			t.Skip("electron sources not in this tree")
		}
		return string(b)
	}
	idx, comp, sw := read("herdr/index.ts"), read("herdr/computers.ts"), read("swarm/routes.ts")
	route := regexp.MustCompile(`(?:app\.(?:get|post|put|delete|patch)\(|route\('[a-z]+', )'(/api/herdr/[^']*)'`)
	if !strings.Contains(idx, "if (process.env.ALMA_GO_HERDR === '1') {") {
		t.Fatal("registerHerdrRoutes no longer returns early under ALMA_GO_HERDR=1")
	}
	n := 0
	for _, m := range route.FindAllStringSubmatch(idx, -1) {
		n++
		if herdrNodeElsewhere(m[1]) {
			t.Fatalf("index.ts route %s taken as mounted elsewhere", m[1])
		}
	}
	if n < 40 {
		t.Fatalf("only %d index.ts routes read", n)
	}
	for _, src := range []string{comp, sw} {
		for _, m := range route.FindAllStringSubmatch(src, -1) {
			if !herdrNodeElsewhere(m[1]) {
				t.Fatalf("route %s, mounted outside registerHerdrRoutes, not kept for Node", m[1])
			}
		}
	}
}
