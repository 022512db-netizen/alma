package server

// G227: the computer-use daemon made sure of in Go while Node is idle.
// The computer-use routes (G22 B69) open their own connection to the
// daemon but asked Node's computerUseManager.ensureDaemon() for its
// socket, so the first action of a launch (an agent's click, the cu MCP's
// first call) woke Node only to spawn the helper. Go's daemon client
// (recorder.CUDaemon, which the screen session and the PiP pump already
// use) does what ensureConnected does: a daemon kept when it holds the
// app's grants (adoptOrReplace), else one spawned on the same socket and
// polled for. Node, waking later, finds it there and keeps it the same
// way. The errors whose text is Node's own (a spawn or connect failure)
// stay Node's; a missing helper and a quitting app answer as Node does.
// computerUseManager.shutdown() is Go's then too: the daemon Go holds is
// asked to stop. Kill switch ALMA_NODE_IDLE_CUDAEMON=1.

import (
	"context"
	"os"
	"runtime"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/nodebridge"
)

func cuDaemonInGo() bool { return os.Getenv("ALMA_NODE_IDLE_CUDAEMON") != "1" }

// cuHelperMissing is ensureConnected's helper_missing message.
const cuHelperMissing = "Alma Computer Use helper not found. Run `pnpm build:computer-use` or reinstall Alma."

// cuQuitting is the helper_stopped message (Go's client after Close).
const cuQuitting = "Alma is quitting."

func cuErrorObject(code, msg string) *jsonx.Object {
	o := jsonx.NewObject()
	o.Set("code", code)
	o.Set("message", msg)
	return o
}

// idleCUEnsure is go-bridge(computer-use)'s daemon answer with ensure, for
// an idle Node.
func (s *Server) idleCUEnsure() (nodebridge.CUDaemon, bool) {
	if !cuDaemonInGo() || !s.idleFor("CU") {
		return nodebridge.CUDaemon{}, false
	}
	hp, ok := s.helperPathCandidates()
	if !ok {
		return nodebridge.CUDaemon{}, false
	}
	out := nodebridge.CUDaemon{HelperPath: hp}
	if hp == nil {
		out.Error = cuErrorObject("helper_missing", cuHelperMissing)
		return out, true
	}
	if runtime.GOOS == "windows" {
		return nodebridge.CUDaemon{}, false // G303: a helper there is a test stand-in; its socket is Node's
	}
	// stale: a fresh look, as Node's own connection would have noticed a
	// daemon gone meanwhile.
	sock, err := s.goCU().Ensure(true)
	switch {
	case err == nil:
		out.SocketPath = sock
	case err.Error() == cuQuitting:
		out.Error = cuErrorObject("helper_stopped", cuQuitting)
	default:
		return nodebridge.CUDaemon{}, false
	}
	return out, true
}

// computerUseShutdown is the driver's Shutdown: Go's daemon client while
// Node is idle (an idle Node holds no daemon of its own), Node's otherwise.
func (s *Server) computerUseShutdown(ctx context.Context) error {
	if cuDaemonInGo() && s.idleFor("CU") {
		s.goCU().Shutdown()
		return nil
	}
	return s.Bridge.ComputerUseShutdown(ctx)
}
