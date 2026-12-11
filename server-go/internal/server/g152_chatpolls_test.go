package server

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/nodechild"
	"github.com/yetone/alma/server-go/internal/router"
)

// G152: an open herdr chat's polls, answered while Node is idle when the
// chat is in no swarm and on no card.
func TestG152ChatPollsIdle(t *testing.T) {
	data := t.TempDir()
	t.Setenv("ALMA_DATA_DIR", data)
	t.Setenv("ALMA_NODE_GEN_LAZY_BOARDS", "")
	s := &Server{Child: nodechild.New(nodechild.Config{Lazy: true})}
	reg := router.New("")
	s.registerChatPollsIdle(reg)
	get := func(p string) string {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, p, nil)
		rt := reg.Lookup(req)
		if rt == nil {
			t.Fatal("no route", p)
		}
		w := httptest.NewRecorder()
		if err := rt.Handler(w, req, nil, false); errors.Is(err, httpx.ErrDefer) {
			return "defer"
		} else if err != nil {
			t.Fatal(err)
		}
		if w.Code != 200 {
			t.Fatal(p, w.Code)
		}
		return strings.TrimSpace(w.Body.String())
	}
	const none = `{"card":null,"board":null}`
	const noSwarm = `{"swarm":null}`

	// Nothing kept yet.
	if got := get("/api/boards/by-pane/w1%3Ap1"); got != none {
		t.Fatal(got)
	}
	if got := get("/api/herdr/swarm?pane=w1%3Ap1"); got != noSwarm {
		t.Fatal(got)
	}

	os.WriteFile(filepath.Join(data, "boards.json"), []byte(`{"boards":[{"id":"b1","name":"Alma","parallel":0}],"cards":[
		{"id":"c1","boardId":"b1","column":"review","chat":{"paneId":"w1:p1","workspaceId":"w1","workspace":"Alma","agent":"claude"}},
		{"id":"c2","boardId":"b1","column":"done","chat":"w1:p5"}]}`), 0o644)
	for p, want := range map[string]string{
		"/api/boards/by-pane/w1:p1":       "defer", // its card: herdr's panes are Node's here (G153)
		"/api/boards/by-pane/%20w1:p1%20": "defer", // paneId.trim()
		"/api/boards/by-pane/w1:p2":       none,
		"/api/boards/by-pane/w1:p5":       none, // c.chat?.paneId of a string
	} {
		if got := get(p); got != want {
			t.Errorf("%s: %s, want %s", p, got, want)
		}
	}
	// A card In progress: Node follows it, so it answers (and starts).
	os.WriteFile(filepath.Join(data, "boards.json"), []byte(`{"boards":[{"id":"b1","name":"Alma","parallel":0}],"cards":[
		{"id":"c1","boardId":"b1","column":"doing","chat":{"paneId":"w1:p1"}}]}`), 0o644)
	if got := get("/api/boards/by-pane/w1:p2"); got != "defer" {
		t.Fatal(got)
	}

	dir := filepath.Join(data, "swarms")
	g151Swarm(t, dir, "sw_a", `{"id":"sw_a","title":"Old","createdAt":"2026-01-01T00:00:00.000Z","updatedAt":"2026-01-02T00:00:00.000Z","done":{"seq":1},
		"members":{"coordinator":{"name":"coordinator","paneId":"w1:p1"},"w1":{"name":"w1","paneId":"w1:p2","killed":true}}}`)
	for q, want := range map[string]string{
		"pane=w1%3Ap1":           "defer", // a member: herdr on Node, its panes are Node's
		"pane=w1:p2":             noSwarm, // killed
		"pane=w1:p3":             noSwarm,
		"pane=w1:p1&pane=w1:p1":  noSwarm, // an array: no pane
		"id=sw_a":                "defer",
		"id=sw_b&pane=w1:p1":     noSwarm, // an id is looked up alone
		"id=&pane=w1:p1":         "defer",
		"":                       noSwarm,
		"pane=w1:p1;x":           "defer",
		"pane=%ZZ":               "defer",
		"etag=x&pane=w1:p9":      noSwarm,
		"pane=w1:p3&id=sw_a&x=1": "defer",
	} {
		if got := get("/api/herdr/swarm?" + q); got != want {
			t.Errorf("?%s: %s, want %s", q, got, want)
		}
	}
	// A member that is no object: memberOf throws there.
	g151Swarm(t, dir, "sw_b", `{"id":"sw_b","updatedAt":"2026-01-02T00:00:00.000Z","done":{"seq":1},"members":{"x":null}}`)
	if got := get("/api/herdr/swarm?pane=w1:p3"); got != "defer" {
		t.Fatal(got)
	}
	if got := get("/api/herdr/swarm?id=sw_c"); got != noSwarm {
		t.Fatal(got)
	}
	if r := s.Child.WakeReason(); r != "" {
		t.Fatal("Node woken:", r)
	}
	t.Setenv("ALMA_NODE_GEN_LAZY_BOARDS", "1")
	if got := get("/api/herdr/swarm?pane=w1:p3"); got != "defer" {
		t.Fatal("kill switch:", got)
	}
}

// swarm.ts snapshot()/memberOf() and board.ts byPane() as ported.
func TestG152ChatPollsNodeSource(t *testing.T) {
	for file, wants := range map[string][]string{
		"swarm/swarm.ts": {
			"        if (typeof q.id === 'string' && q.id) s = this.swarms.get(q.id);\n        else if (typeof q.pane === 'string' && q.pane) s = this.memberOf(q.pane)?.s;\n        if (!s) return { swarm: null };",
			"if (m.paneId === pane && !m.killed && (!best || s.createdAt > best.s.createdAt)) best = { s, m };",
		},
		"swarm/routes.ts": {"route('get', '/api/herdr/swarm', req => swarms.snapshot(query(req)));"},
		"board/board.ts": {
			"        const id = paneId.trim();\n        const card = this.cards\n            .filter(c => c.chat?.paneId === id && this.shown(c))",
			"return card ? this.cardWithBoard(card.id) : { card: null, board: null };",
		},
		"board/routes.ts": {"route('get', '/api/boards/by-pane/:paneId', req => boards.byPane(req.params.paneId));"},
	} {
		src, err := os.ReadFile(filepath.Join("..", "..", "..", "electron", file))
		if err != nil {
			t.Skip(err)
		}
		for _, want := range wants {
			if !strings.Contains(string(src), want) {
				t.Errorf("%s lost %q", file, want)
			}
		}
	}
}
