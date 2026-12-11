package server

// G189: GET /api/raft/status while the Node child is idle. The raft.build
// agent (channels/raft-bridge.ts) is Node's, and an enabled one with a
// credential wakes Node (nodeServiceReason "raft"), so idle there is no
// bridge: Node's answer is the stopped status. Kill switch
// ALMA_NODE_GEN_LAZY_RAFT=1. G284: while Go owns the agent
// (internal/raftbridge) the status is always Go's.

import (
	"net/http"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
)

func (s *Server) registerRaftIdle(r *router.Registry) {
	r.Handle(http.MethodGet, "/api/raft/status", g22IdleGroup, false, s.raftStatusIdle)
}

func (s *Server) raftStatusIdle(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	if s.raftGo() { // G284: the agent is Go's
		httpx.JSON(w, r, http.StatusOK, s.Raft.Status())
		return nil
	}
	if !s.idleFor("RAFT") {
		return httpx.ErrDefer
	}
	o := jsonx.NewObject()
	o.Set("running", false)
	o.Set("connected", false)
	for _, k := range []string{"agentName", "serverName", "startedAt", "lastEventTime", "lastError"} {
		o.Set(k, nil)
	}
	httpx.JSON(w, r, http.StatusOK, o)
	return nil
}
