package server

import (
	"strings"

	"github.com/yetone/alma/server-go/internal/raftbridge"
	"github.com/yetone/alma/server-go/internal/router"
)

// G284: the raft.build agent (channels/raft-bridge.ts) is Go's
// (internal/raftbridge): Node's initializeRaftBot makes no RaftBridge
// while ALMA_GO_RAFT_OWNED=1, so an enabled agent no longer keeps Node
// awake. Kill switch ALMA_NODE_RAFT_BOT=1 (or ALMA_NODE_GEN_OWNER /
// _REGISTRY, through the idle group) leaves the agent to Node.

// raftOwned is whether Go owns the agent, fixed at startup.
func raftOwned(r *router.Registry) bool {
	return r.Enabled(g22IdleGroup) && raftbridge.OwnedEnabled()
}

// raftChildEnv tells Node whether Go owns the agent.
func raftChildEnv(env []string, r *router.Registry) []string {
	out := env[:0:0]
	for _, kv := range env {
		if !strings.HasPrefix(kv, raftbridge.EnvOwned+"=") {
			out = append(out, kv)
		}
	}
	if raftOwned(r) {
		out = append(out, raftbridge.EnvOwned+"=1")
	}
	return out
}

// raftGo is whether Go owns the agent outright.
func (s *Server) raftGo() bool { return s.Raft != nil && s.Raft.Owned() }
