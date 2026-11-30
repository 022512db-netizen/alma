package turns

// Lifecycle endgame F3 (PLAN.md "Lifecycle endgame"): a Go turn whose end
// state Go writes also deletes its generation: writeEndState calls EndGen
// (threads.Service.EndGeneration) before its broadcasts, so the thread is
// idle in Go's registry, and Node's mirror has dropped the controller,
// before generation_completed and thread_generating:false go out. The finish
// says so (GenDeleteByGo) and finalizeTurn leaves the controller to Go's
// frame. Kill switch ALMA_NODE_GEN_DELETE=1 (or the endgame's
// ALMA_NODE_GEN_OWNER=1, slice B's ALMA_NODE_GEN_REGISTRY=1).

import (
	"log"
	"os"
)

func genDeleteInGo() bool {
	return os.Getenv("ALMA_NODE_GEN_DELETE") != "1" && os.Getenv("ALMA_NODE_GEN_OWNER") != "1" && os.Getenv("ALMA_NODE_GEN_REGISTRY") != "1"
}

// genDeleteByGo: Go deletes this turn's generation at its end.
func (t *turn) genDeleteByGo() bool {
	return genDeleteInGo() && t.r.EndGen != nil && (t.p.GenDelete || t.nodeLess())
}

// endGeneration is F3's delete, first thing in writeEndState.
func (t *turn) endGeneration(req bool) {
	if !req {
		return
	}
	if !t.r.EndGen(t.p.ThreadID, t.p.TurnID) {
		log.Printf("[turns] go turn %s: registry no longer names the turn at its end (Node deleted it)", t.p.TurnID)
	}
}
