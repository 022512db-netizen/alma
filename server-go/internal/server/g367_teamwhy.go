package server

import (
	"context"
	"database/sql"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// G367: a team read Go hands to Node woke it as a bare "teamRead": the
// why now names the view (from the fixed list the team routes read) and
// the role this server has, so the next port is the one that wakes.

var teamReadViews = map[string]bool{
	"channels": true, "messages": true, "file": true, "search": true, "policy": true, "members": true,
	"drafts": true, "status": true, "host-invites": true, "host-members": true,
}

func (s *Server) teamReadWhy(ctx context.Context, what string) string {
	view := what
	if !teamReadViews[view] {
		view = "other view"
	}
	role := s.teamRole(ctx)
	if role == "no team" && teamIdleReads[what] {
		if miss := s.teamIdleMiss(ctx, what); miss != "" { // G424
			return view + " as no team (" + miss + ")"
		}
	}
	return view + " as " + role
}

// teamRole: "member", "host", "no team" or "unknown role" (unreadable).
func (s *Server) teamRole(ctx context.Context) string {
	db := s.DB()
	if db == nil || s.Settings == nil {
		return "unknown role"
	}
	var one int
	switch err := db.QueryRowContext(ctx, "SELECT 1 FROM team_membership WHERE id = 1").Scan(&one); {
	case err == nil:
		return "member"
	case err != sql.ErrNoRows:
		return "unknown role"
	}
	st, err := s.Settings.Stored(ctx)
	if err != nil {
		return "unknown role"
	}
	team, _ := jsonx.AsObject(field(st, "team"))
	if host, _ := jsonx.AsObject(field(team, "host")); field(host, "enabled") == true {
		return "host"
	}
	return "no team"
}
