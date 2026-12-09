package server

// G152: what an open herdr chat polls, answered while the Node child is
// idle. The desktop asks GET /api/herdr/swarm?pane= every five seconds and
// GET /api/boards/by-pane/:paneId every twenty for each chat it shows, and
// the phones ask the first too; every answer woke Node, nearly always to
// say the chat is in no swarm and no card started it. Go reads the same
// files (G151's loaders) and gives those answers; a chat that is in a swarm
// or on a card is Node's to describe, and so is everything G151 leaves to
// Node. Kill switch ALMA_NODE_GEN_LAZY_BOARDS=1.

import (
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/store"
)

func (s *Server) registerChatPollsIdle(r *router.Registry) {
	r.Handle(http.MethodGet, "/api/herdr/swarm", g22IdleGroup, false, s.swarmOfPaneIdle)
	r.Handle(http.MethodGet, "/api/boards/by-pane/:paneId", g22IdleGroup, false, s.boardByPaneIdle)
}

// GET /api/boards/by-pane/:paneId: { card: null, board: null } for a chat
// no card started.
func (s *Server) boardByPaneIdle(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	if !s.idleFor("BOARDS") {
		return httpx.ErrDefer
	}
	_, cards, ok := boardsIdleLoad(filepath.Join(store.DataDir(), "boards.json"))
	if !ok {
		return httpx.ErrDefer
	}
	id := jsonx.TrimJS(router.Param(r, "paneId"))
	for _, c := range cards {
		if chat, _ := jsonx.AsObject(c.Val("chat")); chat != nil && chat.Val("paneId") == id {
			return httpx.ErrDefer // the card and its board: Node's views
		}
	}
	o := jsonx.NewRecord(2)
	o.Set("card", nil)
	o.Set("board", nil)
	httpx.JSON(w, r, http.StatusOK, o)
	return nil
}

// GET /api/herdr/swarm: swarms.snapshot(req.query), { swarm: null } for an
// id no swarm has or a pane no member works in.
func (s *Server) swarmOfPaneIdle(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	if !s.idleFor("BOARDS") {
		return httpx.ErrDefer
	}
	q, ok := simpleQueryG152(r.URL.RawQuery)
	if !ok {
		return httpx.ErrDefer
	}
	dir := filepath.Join(store.DataDir(), "swarms")
	if activeSwarm(dir, time.Now()) {
		return httpx.ErrDefer
	}
	swarms, ok := swarmsIdleLoad(dir)
	if !ok || swarmFoundIdle(swarms, q) {
		return httpx.ErrDefer
	}
	o := jsonx.NewRecord(1)
	o.Set("swarm", nil)
	httpx.JSON(w, r, http.StatusOK, o)
	return nil
}

// swarmFoundIdle is snapshot()'s lookup: true where it finds a swarm (or
// where this port is unsure), whose snapshot is Node's to draw.
func swarmFoundIdle(swarms []*jsonx.Object, q url.Values) bool {
	if vs := q["id"]; len(vs) == 1 && vs[0] != "" {
		for _, sw := range swarms {
			if sw.Val("id") == vs[0] {
				return true
			}
		}
		return false
	}
	vs := q["pane"]
	if len(vs) != 1 || vs[0] == "" {
		return false
	}
	// memberOf(pane): a member not killed whose paneId is the pane.
	for _, sw := range swarms {
		members, _ := jsonx.AsObject(sw.Val("members"))
		for _, k := range members.Keys() {
			m, _ := jsonx.AsObject(members.Val(k))
			if m == nil {
				return true // m.paneId threw
			}
			if m.Val("paneId") == vs[0] && !jsonx.Truthy(m.Val("killed")) {
				return true
			}
		}
	}
	return false
}

// simpleQueryG152 is req.query under Express 5's simple query parser
// (node:querystring), where Go reads it the same way: a key given twice is
// an array there (no string), as len(values) != 1 is here.
func simpleQueryG152(raw string) (url.Values, bool) {
	if strings.Count(raw, "&") >= 999 || strings.Contains(raw, ";") {
		return nil, false
	}
	v, err := url.ParseQuery(raw)
	if err != nil {
		return nil, false
	}
	for k, vs := range v {
		if !utf8.ValidString(k) {
			return nil, false
		}
		for _, x := range vs {
			if !utf8.ValidString(x) {
				return nil, false
			}
		}
	}
	return v, true
}
