package threads

// G236: a plain send while Node is awake runs as a Node-less turn too.
// Before it the idle driver (idleturn.go) took a send only while Go's hub
// served /ws/threads alone; once Node had come up for anything (a plugin
// read, a team read, a tool of an earlier turn) every later send went to
// Node's prepare, and each turn's Bash, tool results and MCP cleanups ran
// through Node for the rest of the session. Now a bridged client's plain
// send that Go's entry takes (no plugin touches the turn, Node holds no
// stop of the thread, the provider is not ACP: entryFallback) is built by
// the same builder and run by the runner with no Node frame; what the
// builder gives back goes to Node as forward would have sent it, with the
// claim, the plugin gate's answer and the row Go wrote. The Node it runs
// beside hears of the generation through the registry mirror (MarkLocal:
// its syncs never wipe it), and the turn's broadcasts go out on the bridge
// socket (Broadcast), as for a Node-less turn Node woke during (G27).
//
// While the send is prepared, the client's later frames wait in its queue
// (intercept, drain), as a served control's do; a stop of the thread being
// prepared is served at once (stopPrep), as the idle driver serves it.
// Kill switch: ALMA_NODE_AWAKE_TURN=1.

import (
	"encoding/json"
	"log"
	"os"
	"time"

	"github.com/yetone/alma/server-go/internal/genreg"
	"github.com/yetone/alma/server-go/internal/jsonx"
)

// awakeTurnInGo: G236 is on (ALMA_NODE_AWAKE_TURN=1: a send while Node is
// up goes to Node's prepare, as before).
func awakeTurnInGo() bool { return os.Getenv("ALMA_NODE_AWAKE_TURN") != "1" }

// awakeSend reports whether a claimed send of a bridged client is one the
// driver tries while Node is up: a plain new message, with no source, on
// an idle thread (the claim decided a turn), with Go's generation minted.
func (s *Service) awakeSend(msg []byte, cl claimRef) bool {
	if !awakeTurnInGo() || s.IdleBuild == nil || s.ctl == nil || s.UserSave == nil || !genCreateInGo() || !EntryClaimEnabled() || !entryRowInGo() {
		return false
	}
	if cl.ID == "" || cl.ThreadID == "" || cl.Decision != genreg.DecisionTurn || cl.Gid == 0 || cl.Repeat || s.local() {
		return false
	}
	var f clientFrame
	if json.Unmarshal(msg, &f) != nil || f.Type != "generate_response" || f.Data.ThreadID != cl.ThreadID || truthy(f.Data.Source) {
		return false
	}
	return sendBranch(f.Data.UserMessage, f.Data.RetryOfMessageID, f.Data.ReplaceMessageID, f.Data.Regenerate) == "plain"
}

// awakeTurn is forward for a send awakeSend took: entered as forward
// enters it, then run Node-less, or forwarded with what was done.
func (s *Service) awakeTurn(st *clientState, id string, msg []byte, cl claimRef) {
	if s.ctl.Gen.Writing(cl.ThreadID) {
		if waited, done := s.ctl.Gen.WaitWrites(cl.ThreadID, writeWait); done {
			log.Printf("[genctl] send %s on thread %s: waited %v for a Go write", cl.ID, cl.ThreadID, waited.Round(time.Millisecond))
		}
	}
	plugins := s.pluginGate(msg, cl)
	row := s.entryClaim(msg, cl, plugins)
	if row == nil {
		s.forwardWith(st.c, id, msg, cl, plugins, nil) // entry stays in Node: forward's send
		return
	}
	if s.OnEntry != nil {
		s.OnEntry(cl.ThreadID, msg, true)
	}
	ok := s.idleRun(msg, cl, row, func(why string) {
		log.Printf("[GoAwake] send %s on thread %s: Node prepares it (%s)", cl.ID, cl.ThreadID, why)
		s.forwardWith(st.c, id, msg, cl, plugins, row)
	})
	if ok {
		log.Printf("[GoAwake] send %s on thread %s: run Node-less with Node up", cl.ID, cl.ThreadID)
	}
}

// awakeStarted reports whether a send Go started itself (SendClaimed: a
// goal's, a loop's, a scheduled send's) is one the driver tries while Node
// is up (G236): a plain message. A steering follow-up stays Node's then:
// the steers it picks up may sit in Node's queue.
func awakeStarted(frame []byte) bool {
	if !awakeTurnInGo() {
		return false
	}
	var f clientFrame
	if json.Unmarshal(frame, &f) != nil || f.Type != "generate_response" {
		return false
	}
	return sendBranch(f.Data.UserMessage, f.Data.RetryOfMessageID, f.Data.ReplaceMessageID, f.Data.Regenerate) == "plain"
}

// prepStopOf is the thread of a stop for a send the driver prepares
// (idleprep.go); "" for any other frame.
func (s *Service) prepStopOf(msg []byte) string {
	if !prepStopInGo() {
		return ""
	}
	var f localFrame
	if err := json.Unmarshal(msg, &f); err != nil || f.Type != "stop_generation" || f.Data == nil || jsonx.Truthy(f.Data.ExpectedCronGeneration) {
		return ""
	}
	tid, ok := f.Data.ThreadID.(string)
	if !ok || !s.preparing(tid) {
		return ""
	}
	return tid
}
