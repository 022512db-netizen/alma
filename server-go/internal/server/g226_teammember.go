package server

// G226: a member's team reads answered in Go while Node is idle. G47 holds
// the member's socket to its host; with it Go keeps TeamClient's state and
// lastError (teammember.ClientState), so GET /api/team/status no longer
// wakes Node at launch, and the GETs a member relays to its host
// (channels, messages, search, policy, members) are relayed from Go as
// TeamClient.request sends them. A state Go cannot tell (a lastError whose
// text is ws's or fetch's own), a transport error and any odd answer stay
// Node's. Kill switch ALMA_NODE_IDLE_TEAMREADS=1.

import (
	"context"
	"database/sql"
	"errors"
	"os"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/teammember"
)

func teamMemberReadsEnabled() bool { return os.Getenv("ALMA_NODE_IDLE_TEAMREADS") != "1" }

// errTeamMemberNode leaves a member read to Node.
var errTeamMemberNode = errors.New("team member read left to Node")

// teamMemberRelayed are the reads a member's route relays to its host.
var teamMemberRelayed = map[string]bool{
	"channels": true, "messages": true, "file": true, "search": true, "policy": true, "members": true,
}

// teamMemberProfile is getMembership()'s row.
type teamMemberProfile struct {
	hostURL, memberID, name, teamName string
	email, avatar                     sql.NullString
}

// teamMemberIdleRead is an idle member that hosts nothing, with G47's watcher.
func (s *Server) teamMemberIdleRead(ctx context.Context) (*sql.DB, *jsonx.Object, *teammember.Watcher, *teamMemberProfile, bool) {
	if !teamMemberReadsEnabled() || !s.idleFor("TEAM") {
		return nil, nil, nil, nil, false
	}
	w := s.teamWatcher.Load()
	db := s.DB()
	if w == nil || db == nil {
		return nil, nil, nil, nil, false
	}
	var p teamMemberProfile
	if err := db.QueryRowContext(ctx, `SELECT host_url, member_id, name, email, avatar, team_name FROM team_membership WHERE id = 1`).
		Scan(&p.hostURL, &p.memberID, &p.name, &p.email, &p.avatar, &p.teamName); err != nil {
		return nil, nil, nil, nil, false
	}
	st, err := s.Settings.Stored(ctx)
	if err != nil {
		return nil, nil, nil, nil, false
	}
	team, _ := jsonx.AsObject(field(st, "team"))
	if host, _ := jsonx.AsObject(field(team, "host")); field(host, "enabled") == true {
		return nil, nil, nil, nil, false // a woken Node hosts
	}
	return db, st, w, &p, true
}

// teamMemberRead is readTeamForGo for an idle member.
func (s *Server) teamMemberRead(ctx context.Context, what string) (*jsonx.Object, bool) {
	if what != "status" && what != "drafts" && !teamMemberRelayed[what] {
		return nil, false
	}
	db, st, w, p, ok := s.teamMemberIdleRead(ctx)
	if !ok {
		return nil, false
	}
	o := jsonx.NewObject()
	o.Set("hosting", false)
	o.Set("member", true)
	switch what {
	case "drafts":
		o.Set("value", nil) // a fresh TeamCore holds no draft
		return o, true
	case "status":
		state, lastError, known := w.ClientState()
		if !known {
			return nil, false
		}
		email := ""
		if p.email.Valid {
			email = p.email.String
		}
		var avatar any
		if p.avatar.Valid {
			avatar = p.avatar.String
		}
		client := jsonx.NewObject()
		client.Set("joined", true)
		client.Set("hostUrl", p.hostURL)
		client.Set("memberId", p.memberID)
		client.Set("name", p.name)
		client.Set("email", email)
		client.Set("avatar", avatar)
		client.Set("teamName", p.teamName)
		client.Set("state", state)
		client.Set("lastError", lastError)
		m := jsonx.NewObject()
		m.Set("memberId", p.memberID)
		m.Set("name", p.name)
		m.Set("email", email)
		m.Set("avatar", avatar)
		return s.teamStatusIdle(ctx, db, st, o, client, m)
	}
	return o, true // the route relays it (teamMemberRelay)
}

// teamMemberRelay is team.MemberFunc: TeamClient.request('GET', path).
func (s *Server) teamMemberRelay(ctx context.Context, path string) (any, int, string, error) {
	db, _, w, p, ok := s.teamMemberIdleRead(ctx)
	if !ok {
		return nil, 0, "", errTeamMemberNode
	}
	m, err := teammember.Read(ctx, db)
	if err != nil || m == nil || m.HostURL != p.hostURL {
		return nil, 0, "", errTeamMemberNode
	}
	res, err := w.Relay(ctx, m, path)
	if err != nil {
		return nil, 0, "", err
	}
	return res.Data, res.Status, res.Message, nil
}
