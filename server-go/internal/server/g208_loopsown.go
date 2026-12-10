package server

// G208: thread loops stay in Go after Node wakes. G50 ran Go's loop timer
// only while Node was idle and gave the loops back to Node's restoreLoops
// the moment Node was asked for. Now a launch whose loops Go took keeps
// them for the whole run, as G158/G162 keep swarms and boards:
//
//   - the first to decide owns the loops: Go's idle launch (loopTimerIdle,
//     loopsTake) or Node's first start (nodeMoreEnv, loopGoNodeEnv). A
//     launch that starts Node at once leaves them Node's, as before;
//   - Node started after Go took them is told ALMA_GO_LOOPS=1: its
//     restoreLoops reads nothing and ensureLoopTimer starts no timer;
//   - Go's timer no longer ends when Node is asked for. With Node up its
//     turns go to Node's handler (threads.StartTurn's upstream send), its
//     busy check is the registry that mirrors Node's generations, and
//     loop_updated goes through Node's broadcastThreadSync (ThreadSync);
//   - a fire nobody took (Node still starting) puts the loop back and
//     asks for Node; the next tick fires it. A loop Go cannot read is left
//     alone (Node's timer would not fire it either). A tick that fails
//     tries again on the next;
//   - loop writes: Go's (B45) reach the set through threads-rt
//     loop-written in Go whether Node is idle or not; one Go gives to Node
//     (ErrDefer) puts the thread in the set under a short watch, so the
//     tick finds Node's write once it lands;
//   - GET /api/loops is Go's list whether Node is idle or not.
//
// Kill switch ALMA_NODE_LOOPS_WOKEN=1: G50 as it was (Node takes the loops
// when it wakes). Ownership needs B45 (Go's loop routes) on.

import (
	"log"
	"os"
	"time"

	"github.com/yetone/alma/server-go/internal/threadshttp"
)

const (
	loopsGoKey     = "ALMA_GO_LOOPS"         // told to Node: no loop timer
	loopsWokenKill = "ALMA_NODE_LOOPS_WOKEN" // G50: Node takes them on waking
	loopWatchMs    = 60_000                  // a deferred write's watch
)

const (
	loopOwnerNone int32 = iota
	loopOwnerGo
	loopOwnerNode
)

// loopsOwnable: this launch can keep its loops in Go after Node wakes.
func (s *Server) loopsOwnable() bool {
	return os.Getenv(loopsWokenKill) != "1" && s.Registry != nil && s.Registry.Enabled(threadshttp.Group)
}

// loopsTake decides for Go at an idle launch; false = Node's, or G50's
// idle-only timer.
func (s *Server) loopsTake() bool {
	return s.loopsOwnable() && s.loopOwner.CompareAndSwap(loopOwnerNone, loopOwnerGo)
}

// loopsOwned: Go's timer holds the loops (G208).
func (s *Server) loopsOwned() bool { return s.loopOwner.Load() == loopOwnerGo }

// loopGoNodeEnv is nodeMoreEnv's part: an undecided launch gives the loops
// to the Node starting now; Go's are told to Node.
func (s *Server) loopGoNodeEnv() []string {
	s.loopOwner.CompareAndSwap(loopOwnerNone, loopOwnerNode)
	if !s.loopsOwned() {
		return nil
	}
	return []string{loopsGoKey + "=1"}
}

// loopDeferred is threadshttp's LoopDeferred: a loop write Node answers
// while Go holds the loops.
func (s *Server) loopDeferred(threadID string) {
	if !s.loopsOwned() || threadID == "" {
		return
	}
	if t := s.liveLoops(); t != nil && t.watch(threadID, float64(time.Now().UnixMilli())+loopWatchMs) {
		log.Printf("[Loop] thread %s: loop written by Node, watched in Go", threadID)
	}
}
