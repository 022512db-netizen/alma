package threads

// Lifecycle endgame F3 (PLAN.md "Lifecycle endgame"): Go deletes a Go
// turn's generation at its end. writeEndState (turns/endstate.go) calls
// EndGeneration before the end state's broadcasts: Go's registry drops the
// turn's entry and Node's mirror gets
//
//	Go → Node  {"type":"__alma_go","op":"gen","action":"delete","threadId":"…","turnId":"…","gid":G}
//
// on the bridge socket ahead of everything the end sends, so Node deletes
// the controller of generation G (no abort; finalizeTurn left it for this
// frame) before it sees the end state. Node's delete goes on to Go as its
// numbered gen frame, which then finds nothing. Kill switch
// ALMA_NODE_GEN_DELETE=1 (or ALMA_NODE_GEN_OWNER=1, ALMA_NODE_GEN_REGISTRY=1):
// finalizeTurn deletes, as before.

import (
	"context"
	"log"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

type genDeleteFrame struct {
	Type     string `json:"type"`
	Op       string `json:"op"`
	Action   string `json:"action"`
	ThreadID string `json:"threadId"`
	TurnID   string `json:"turnId"`
	Gid      uint64 `json:"gid"`
}

// EndGeneration ends the Go turn's generation in Go and sends Node's
// mirror its delete. false: the registry does not name the turn (a newer
// generation took the thread, or the controls are off); nothing was sent.
func (s *Service) EndGeneration(threadID, turnID string) bool {
	if s.ctl == nil {
		return false
	}
	e, ok := s.ctl.Gen.Get(threadID)
	if !ok || e.TurnID != turnID {
		return false
	}
	if s.nodeLessTurn(turnID) {
		// G7 (d) step 6: Node holds no controller of a Node-less turn and
		// may not run at all; an attached Node's mirror hears of the
		// delete through publishGen.
		_, ok = s.ctl.Gen.EndGoTurn(threadID, turnID)
		return ok
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	// The frame first: Node deletes before it reads Go's next state frame.
	if err := s.Channel.SendUpstream(ctx, jsonx.Marshal(genDeleteFrame{Type: "__alma_go", Op: "gen", Action: "delete", ThreadID: threadID, TurnID: turnID, Gid: e.Gid})); err != nil {
		log.Printf("[genctl] thread %s: go turn %s: delete frame: %v (Node deletes at the end state)", threadID, turnID, err)
		return false
	}
	_, ok = s.ctl.Gen.EndGoTurn(threadID, turnID)
	return ok
}
