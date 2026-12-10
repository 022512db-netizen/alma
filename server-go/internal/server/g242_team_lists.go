package server

// G242: the organizer's lists answered while Node is idle. readTeamForGo's
// host-invites and host-members reads are svc.listInvites() and
// svc.listMembers() (the team tables) and, for members, the ids connected
// to TeamCore's host, which hosts only when settings.team.host is enabled
// (and that wakes Node at boot): an idle Node's is no one. A member of a
// team asked for them at launch (the team page), which woke Node.
// Kill switch ALMA_NODE_GEN_LAZY_TEAMLISTS=1.

import (
	"context"
	"database/sql"
	"errors"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/teamhost"
)

func (s *Server) teamHostListIdle(ctx context.Context, what string) (*jsonx.Object, bool) {
	if (what != "host-invites" && what != "host-members") || !lazyIdleOn("TEAMLISTS") || !s.idleFor("TEAM") {
		return nil, false
	}
	db := s.DB()
	if db == nil {
		return nil, false
	}
	var one int
	err := db.QueryRowContext(ctx, "SELECT 1 FROM team_membership WHERE id = 1").Scan(&one)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, false
	}
	member := err == nil
	st, err := s.Settings.Stored(ctx)
	if err != nil {
		return nil, false
	}
	team, _ := jsonx.AsObject(field(st, "team"))
	if host, _ := jsonx.AsObject(field(team, "host")); field(host, "enabled") == true {
		return nil, false // a woken Node hosts
	}
	o := jsonx.NewObject()
	o.Set("hosting", false)
	o.Set("member", member)
	if what == "host-invites" {
		list, ok := teamhost.ListInvites(ctx, db)
		if !ok {
			return nil, false
		}
		o.Set("value", list)
		return o, true
	}
	list, ok := teamhost.ListMembers(ctx, db)
	if !ok {
		return nil, false
	}
	o.Set("value", list)
	o.Set("connected", []any{})
	return o, true
}
