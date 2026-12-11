package server

// G47: a team membership no longer starts Node at launch. While Node is
// idle Go holds the member's socket to the host (internal/teammember):
// the team's name, deleted and edited posts' clues, and a post that
// addresses me wakes Node, whose TeamClient then reads it as before.
//
// Node still starts at launch for a member when the kill switch
// ALMA_NODE_GEN_LAZY_TEAMMEMBER=1 is set, or when this instance also hosts
// a team. The "system" proxy is Go's reading of the OS settings (G359);
// with ALMA_NODE_SYSTEM_PROXY=1 it is Node's again, and a member whose host
// goes through it starts Node.

import (
	"context"
	"database/sql"
	"encoding/json"
	"log"
	"net/http"
	"net/url"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/providers"
	"github.com/yetone/alma/server-go/internal/teammember"
)

// teamMemberBootNeed is lazyBootNeed's membership step ("" none).
func (s *Server) teamMemberBootNeed(ctx context.Context, db *sql.DB, st *jsonx.Object) string {
	m, err := teammember.Read(ctx, db)
	if err != nil {
		return "team membership unreadable"
	}
	if m == nil {
		return ""
	}
	if teammember.Kill() || s.Threads == nil {
		return "team membership"
	}
	team, _ := jsonx.AsObject(field(st, "team"))
	if host, _ := jsonx.AsObject(field(team, "host")); field(host, "enabled") == true {
		return "team membership (hosting too)"
	}
	if !teammember.PrivateHost(m.HostURL) {
		u, err := url.Parse(m.HostURL)
		if err != nil || u.Host == "" {
			return "team membership (host address)"
		}
		if nodeSystemProxy() && providers.SystemProxy(ctx, s.DB, u.Hostname()) {
			return "team membership (system proxy)"
		}
	}
	return ""
}

var teamDirectTransport = &http.Transport{Proxy: nil, ForceAttemptHTTP2: true, IdleConnTimeout: 90 * time.Second}

// teamMemberHTTP is client.ts's proxy rule: the configured proxy for a
// public host, never for one on this LAN; "system" is the OS's (G359).
func (s *Server) teamMemberHTTP(hostURL string) *http.Client {
	if teammember.PrivateHost(hostURL) {
		return &http.Client{Transport: teamDirectTransport}
	}
	return &http.Client{Transport: providers.SystemGlobalTransport{DB: s.DB, Resolve: s.systemProxy}}
}

// teamMemberIdle starts the watcher of an idle launch; it ends when Node
// is asked for.
func (s *Server) teamMemberIdle(ctx context.Context) {
	if teammember.Kill() || s.Child == nil {
		return
	}
	db := s.DB()
	if db == nil {
		return
	}
	if m, err := teammember.Read(ctx, db); err != nil || m == nil {
		return
	}
	wctx, cancel := context.WithCancel(ctx)
	go func() {
		_ = s.Child.WaitDemanded(wctx)
		cancel()
	}()
	w := teammember.New(teammember.Config{
		DB:   s.DB,
		HTTP: s.teamMemberHTTP,
		Wake: func(reason string) {
			if s.lazyWants() {
				s.need(reason)
			}
		},
		Broadcast: func(ctx context.Context, typ string, data any) {
			if err := s.Threads.Broadcast(ctx, typ, json.RawMessage(jsonx.Marshal(data)), nil); err != nil {
				log.Printf("[Team] %s: %v", typ, err)
			}
		},
		Logf:      log.Printf,
		ReadClues: s.teamClueReader(),
	})
	s.teamWatcher.Store(w) // G226: its state answers GET /api/team/status
	go w.Run(wctx)
	log.Printf("[GoLazy] team membership: Go holds the host socket until Node wakes")
}
