package turns

// Lifecycle slice D2 (PLAN.md "Lifecycle slice D: the finish"): the end
// state of a Go turn that finished with an outcome. finalizeTurn still makes
// its takeover check and Node's in-memory cleanup (the registry entry, the
// per-thread contexts) in its one tick; when the turn still owned its
// thread, the finish answers `endState` and Go writes isGenerating false and
// the bare `thread_generating:false` (no `reason`: only a reset carries
// `reason:'reset'`, postmortem 012). Node holds the thread's stops, steers
// and new turns behind the finish's tail until /turn/end-state, so nothing
// lands between the cleanup and these writes, as in Node's tick. The error
// path's end state comes before its generation_error and stays Node's (D4).
// ALMA_NODE_TURN_END_STATE=1, or the slice's ALMA_NODE_TURN_FINISH=1, leaves
// it to Node.

import (
	"context"
	"log"
	"os"
	"time"

	"github.com/yetone/alma/server-go/internal/nodebridge"
)

func endStateInGo() bool {
	return os.Getenv("ALMA_NODE_TURN_END_STATE") != "1" && os.Getenv("ALMA_NODE_TURN_FINISH") != "1"
}

// endStater is the bridge's /turn/end-state (nodebridge.Client).
type endStater interface {
	TurnEndState(ctx context.Context, req nodebridge.TurnEndStateRequest) error
}

// endStateByGo reports whether this turn's finish asks to write the end state.
func (t *turn) endStateByGo() bool {
	if !endStateInGo() || t.r.Threads == nil || t.r.DB == nil || t.r.DB() == nil {
		return false
	}
	_, ok := t.r.Bridge.(endStater)
	return ok
}

// writeEndState is finalizeTurn's end-state writes for the finish's id:
// isGenerating false, then thread_generating false; after a fence (the
// broadcast is out before settleTurnEnd's) Node is told, and settles the
// turn's end. A write that failed is Node's (written false).
func (t *turn) writeEndState(id string) {
	threadID := t.p.ThreadID
	ctx, cancel := context.WithTimeout(context.Background(), bridgeCallTimeout)
	defer cancel()
	written := false
	if _, err := t.r.DB().ExecContext(ctx, `UPDATE chat_threads SET is_generating = 0, updated_at = ? WHERE id = ?`, jsISO(time.Now()), threadID); err != nil {
		log.Printf("[turns] go turn %s: end state is_generating: %v (Node writes it)", t.p.TurnID, err)
	} else if err := t.r.Threads.Broadcast(ctx, "thread_generating", map[string]any{"id": threadID, "isGenerating": false}, nil); err != nil {
		log.Printf("[turns] go turn %s: end state thread_generating: %v (Node writes it)", t.p.TurnID, err)
	} else {
		written = true
		t.r.fence()
	}
	if err := t.r.Bridge.(endStater).TurnEndState(ctx, nodebridge.TurnEndStateRequest{ID: id, Written: written}); err != nil {
		// Node writes it itself when no call comes (END_STATE_HOLD_MS).
		log.Printf("[turns] go turn %s: end-state: %v", t.p.TurnID, err)
		return
	}
	if written {
		log.Printf("[turns] go turn %s: end state written in Go", t.p.TurnID)
	}
}
