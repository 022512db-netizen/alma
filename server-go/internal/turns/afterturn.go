// G5c (go-bridge(turn-finish)): a Go turn runs finalizeTurn's after-turn
// pipelines itself (internal/afterturn).
//
// The outcome lists the steps Go offers (afterTurnByGo); finalizeTurn marks
// a step due where it would have started it, and /turn/finish answers
// afterTurn {messageId, steps}. Go starts them once the finish answers
// without `aborted`.
//
// Kill switch ALMA_NODE_GEN_FINALIZE=1 (or ALMA_NODE_GEN_OWNER=1 /
// ALMA_NODE_GEN_REGISTRY=1): nothing is offered, finalizeTurn runs them.
package turns

import (
	"log"
	"strings"

	"github.com/yetone/alma/server-go/internal/nodebridge"
)

// AfterTurnHost runs the after-turn steps.
type AfterTurnHost interface {
	// Steps is what a turn offers (nil: none).
	Steps() []string
	// Run starts the due steps for the stored assistant message (the
	// finish's afterTurn: messageId, and the memory step's clock).
	Run(threadID string, at *nodebridge.TurnAfterTurn, steps []string)
}

func (r *Runner) afterTurnSteps() []string {
	if !g5InGo() || r.AfterTurn == nil {
		return nil
	}
	return r.AfterTurn.Steps()
}

// finishAfterTurn starts the steps the finish left to Go.
func (t *turn) finishAfterTurn(o *nodebridge.TurnOutcome, resp *nodebridge.TurnFinishResponse, err error) {
	if o == nil || len(o.AfterTurnByGo) == 0 || err != nil || resp == nil || resp.Aborted || resp.AfterTurn == nil ||
		resp.AfterTurn.MessageID == "" || len(resp.AfterTurn.Steps) == 0 || t.r.AfterTurn == nil {
		return
	}
	offered := map[string]bool{}
	for _, s := range o.AfterTurnByGo {
		offered[s] = true
	}
	var due []string
	for _, s := range resp.AfterTurn.Steps {
		if offered[s] {
			due = append(due, s)
		}
	}
	if len(due) == 0 {
		return
	}
	t.r.AfterTurn.Run(t.p.ThreadID, resp.AfterTurn, due)
	log.Printf("[turn-finish] thread %s: %s run in Go", t.p.ThreadID, strings.Join(due, ", "))
}
