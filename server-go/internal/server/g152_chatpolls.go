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

// GET /api/boards/by-pane/:paneId: the card that started the chat with its
// board (G153), { card: null, board: null } for a chat no card started.
func (s *Server) boardByPaneIdle(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	if s.boards != nil { // G162: the boards are Go's
		httpx.JSON(w, r, http.StatusOK, s.boards.ByPane(router.Param(r, "paneId")))
		return nil
	}
	if !s.idleFor("BOARDS") || s.projectBoardsInHerdr() {
		return httpx.ErrDefer
	}
	boards, cards, ok := boardsIdleLoad(filepath.Join(store.DataDir(), "boards.json"))
	if !ok {
		return httpx.ErrDefer
	}
	o, ok := s.boardByPaneView(boards, cards, jsonx.TrimJS(router.Param(r, "paneId")))
	if !ok {
		return httpx.ErrDefer
	}
	httpx.JSON(w, r, http.StatusOK, o)
	return nil
}

// GET /api/herdr/swarm: swarms.snapshot(req.query), { swarm: null } for an
// id no swarm has or a pane no member works in, and the swarm's panel
// (G154) for one that has finished.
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
	swarms, dirs, ok := swarmsIdleLoadDirs(dir)
	if !ok {
		return httpx.ErrDefer
	}
	sw, ok := swarmOfQueryIdle(swarms, q)
	if !ok {
		return httpx.ErrDefer
	}
	if sw == nil {
		o := jsonx.NewRecord(1)
		o.Set("swarm", nil)
		httpx.JSON(w, r, http.StatusOK, o)
		return nil
	}
	// G154: its panel.
	id, _ := sw.Val("id").(string)
	rt := s.herdrRT
	if dirs[id] == "" || rt == nil || rt.Hub == nil {
		return httpx.ErrDefer // herdr on Node: its panes are Node's
	}
	var snap *jsonx.Object
	if rt.Hub.Online() {
		snap = rt.Hub.CurrentSnapshot()
	}
	panes, ok := herdrPanesIdle(snap)
	if !ok {
		return httpx.ErrDefer
	}
	o, ok := swarmSnapshotIdle(filepath.Join(dir, dirs[id]), sw, q, panes, float64(time.Now().UnixMilli()))
	if !ok {
		return httpx.ErrDefer
	}
	httpx.JSON(w, r, http.StatusOK, o)
	return nil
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
