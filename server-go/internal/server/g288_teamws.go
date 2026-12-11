package server

// G288: the organizer's Team page while Go hosts the team with Node idle.
// The page opens /ws/team; Node's handler sends the TeamClient's status
// (a fresh one: the organizer is a member of no team) and then relays
// emitTeamLocal: every TeamCore.fanOut frame, and broadcastTeamStatus
// after a tunnel status change. teamws takes that socket now (Idle), the
// teamhost Runtime's fanOut reaches it (Config.Local → Hub.Broadcast),
// and a tunnel status change while Node is idle runs broadcastTeamStatus
// here (Config.StatusChanged). ALMA_NODE_GEN_LAZY_TEAMHOSTWS=1 leaves the
// socket to Node, which it wakes.

import (
	"context"
	"log"
	"net/http"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/teamws"
)

// teamWSIdle is teamws's Idle: no team at all (G23), or the team Go
// hosts while Node is idle (G288); never a phone's socket.
func (s *Server) teamWSIdle(r *http.Request) bool {
	if !s.idleFor("TEAMWS") || isPhoneRequest(r.Header) {
		return false
	}
	if _, _, none := s.teamNone(r.Context()); none {
		return true
	}
	return s.teamHostWSIdle(r.Context())
}

// teamHostWSIdle reports a /ws/team socket Go takes while it hosts: the
// status read Go answers for the Team page (G283) is the gate.
func (s *Server) teamHostWSIdle(ctx context.Context) bool {
	if !lazyIdleOn("TEAMHOSTWS") {
		return false
	}
	_, ok := s.teamHostStatusIdle(ctx, "status")
	return ok
}

// teamHostStatusChanged is broadcastTeamStatus: {...hostStatus(), relay}
// as team_status on /ws/threads (broadcastThreadSync) and to the
// organizer's /ws/team sockets (emitTeamLocal).
func (s *Server) teamHostStatusChanged() {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	out, ok := s.teamHostStatusIdle(ctx, "status")
	if !ok {
		return // Node is up (it broadcasts), or Go does not host
	}
	data, ok := teamStatusData(out)
	if !ok {
		return
	}
	if s.Bridge != nil {
		if err := s.Bridge.ThreadSync(ctx, "team_status", data); err != nil {
			log.Printf("[GoTeam] team_status: %v", err)
		}
	}
	s.TeamWS.Broadcast(teamws.StatusFrame(data, time.Now()))
}

// teamStatusData is `{ ...core.hostStatus(), relay: teamRelayStatus() }`
// from the status read's parts.
func teamStatusData(status *jsonx.Object) (*jsonx.Object, bool) {
	hs, ok := jsonx.AsObject(status.Val("hostStatus"))
	if !ok {
		return nil, false
	}
	relay, ok := jsonx.AsObject(status.Val("relay"))
	if !ok {
		return nil, false
	}
	data := jsonx.NewObject()
	for _, k := range hs.Keys() {
		data.Set(k, hs.Val(k))
	}
	data.Set("relay", relay)
	return data, true
}
