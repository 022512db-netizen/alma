package server

// G424: "TeamRead (status as no team)" woke Node, and the why did not say
// which of the idle status read's steps Go could not take. teamIdleMiss
// runs them again (reads only) and names the first one that fails.

import (
	"context"

	"github.com/yetone/alma/server-go/internal/mobilerelay"
	"github.com/yetone/alma/server-go/internal/teamhost"
)

// teamIdleMiss is the fixed phrase of the step teamReadIdle failed on for
// what, on a server with no team ("" when none fails).
func (s *Server) teamIdleMiss(ctx context.Context, what string) string {
	switch {
	case !s.lazy():
		return "" // Node runs: nothing woke it
	case !lazyIdleOn("TEAM"):
		return "off"
	case !s.Child.Idle():
		return "Node not idle"
	}
	db, st, ok := s.teamNone(ctx)
	if !ok {
		return "team state"
	}
	if what != "status" {
		return ""
	}
	if !lazyIdleOn("TEAMSTATUS") {
		return "status off"
	}
	if _, why := teamhost.HostSettingsWhy(st); why != "" {
		return "host settings: " + why // G432
	}
	var n float64
	if db.QueryRowContext(ctx, "SELECT COUNT(*) FROM team_channels").Scan(&n) != nil ||
		db.QueryRowContext(ctx, "SELECT COUNT(*) FROM team_members WHERE status = 'active'").Scan(&n) != nil {
		return "team tables"
	}
	if _, _, ok := mobilerelay.StoredSignIn(st); !ok {
		return "relay sign-in"
	}
	return ""
}
