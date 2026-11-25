package server

// G22: state a lazy Node child would only build when it starts, answered
// while it is idle.
//
//   - GET /api/activity-recorder/config: with no settings.activityRecorder
//     (a section makes Node start at boot, lazyBootNeed) the recorder a
//     Node started now builds holds normalizeConfig(DEFAULT_CONFIG), its
//     outputDir under the child's HOME. Kill switch
//     ALMA_NODE_GEN_LAZY_ACTIVITY=1 (with G19b's status answer).
//   - The team reads (readTeamForGo) of a server that neither hosts a team
//     nor is a member of one: TeamCore hosts only when settings.team.host
//     is enabled (which wakes Node at boot), the membership is the
//     team_membership row, and a fresh TeamCore holds no draft. The routes
//     answer 409 "Not a member of any team" (drafts {draft:null}) without
//     Node. Kill switch ALMA_NODE_GEN_LAZY_TEAM=1.

import (
	"context"
	"database/sql"
	"runtime"

	"github.com/yetone/alma/server-go/internal/activity"
	"github.com/yetone/alma/server-go/internal/jsonx"
)

func (s *Server) activityConfigIdle(ctx context.Context) (*jsonx.Object, bool) {
	if runtime.GOOS == "windows" || !s.idleFor("ACTIVITY") {
		return nil, false
	}
	home := s.nodeGetenv("HOME")
	if home == "" {
		return nil, false
	}
	st, err := s.Settings.Stored(ctx)
	if err != nil {
		return nil, false
	}
	if st != nil { // nil: no settings row yet, Node's default too
		if v, has := st.Get("activityRecorder"); has && v != nil {
			return nil, false // Node's config is the section's
		}
	}
	return activity.DefaultConfig(home), true
}

// teamIdleReads are the reads whose answer, hosting nothing and a member
// of nothing, carries no state.
var teamIdleReads = map[string]bool{
	"channels": true, "messages": true, "file": true, "search": true,
	"policy": true, "members": true, "drafts": true,
}

func (s *Server) teamRead(ctx context.Context, what string, args map[string]string) (*jsonx.Object, error) {
	if o, ok := s.teamReadIdle(ctx, what); ok {
		return o, nil
	}
	return s.Bridge.TeamRead(ctx, what, args)
}

func (s *Server) teamReadIdle(ctx context.Context, what string) (*jsonx.Object, bool) {
	if !teamIdleReads[what] || !s.idleFor("TEAM") {
		return nil, false
	}
	db := s.DB()
	if db == nil {
		return nil, false
	}
	var one int
	if err := db.QueryRowContext(ctx, "SELECT 1 FROM team_membership WHERE id = 1").Scan(&one); err != sql.ErrNoRows {
		return nil, false // a member, or a table Go cannot read
	}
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
	o.Set("member", false)
	if what == "drafts" {
		o.Set("value", nil)
	}
	return o, true
}
