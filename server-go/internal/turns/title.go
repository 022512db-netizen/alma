// G5a (go-bridge(turn-finish)): a Go turn runs finalizeTurn's completion-pass
// title schedule itself.
//
// finalizeTurn (server.ts), once the assistant row is saved and the stream
// left no captured error, calls scheduleThreadTitleGeneration(threadId,
// freshMessages) with the thread's rows; with Go titles on (S4c) that is a
// go_call to /__alma_go/title/schedule, so Go's own title state was reached
// through Node. A Go turn now says titleByGo in its outcome: finalizeTurn
// answers titleDue instead when it reaches that call and Node has no title
// hand-off of the thread in flight (its per-thread chain or its own
// generation: Node keeps the call then, so the passes stay in order), and
// Go schedules it from the stored rows once /turn/finish answers without
// `aborted`. Go's fallback (a reason its title code cannot run it) asks
// Node's scheduleThreadTitleGenerationInNode over threads-rt (op
// title-node), as Node's own fallback did.
//
// Kill switch ALMA_NODE_GEN_FINALIZE=1 (or ALMA_NODE_GEN_OWNER=1 /
// ALMA_NODE_GEN_REGISTRY=1): finalizeTurn schedules it, as before.
package turns

import (
	"context"
	"log"
	"os"
	"time"

	"github.com/yetone/alma/server-go/internal/nodebridge"
)

// g5InGo reports whether a Go turn runs finalizeTurn's side effects
// that G5 moved (kill switch ALMA_NODE_GEN_FINALIZE=1, implied by
// ALMA_NODE_GEN_OWNER=1 and ALMA_NODE_GEN_REGISTRY=1).
func g5InGo() bool {
	return os.Getenv("ALMA_NODE_GEN_FINALIZE") != "1" && os.Getenv("ALMA_NODE_GEN_OWNER") != "1" &&
		os.Getenv("ALMA_NODE_GEN_REGISTRY") != "1"
}

// titler is the Go title service's completion-pass schedule while Go owns
// titles and G5 is on, else nil.
func (r *Runner) titler() func(ctx context.Context, threadID string) {
	if !g5InGo() || r.Title == nil {
		return nil
	}
	return r.Title()
}

// finishTitle is finalizeTurn's completion-pass title schedule for a turn
// whose outcome said titleByGo and whose finish answered titleDue.
func (t *turn) finishTitle(o *nodebridge.TurnOutcome, resp *nodebridge.TurnFinishResponse, err error) {
	if o == nil || !o.TitleByGo || err != nil || resp == nil || resp.Aborted || !resp.TitleDue {
		return
	}
	if sched := t.r.titler(); sched != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		sched(ctx, t.p.ThreadID)
		log.Printf("[turn-finish] thread %s: title scheduled in Go", t.p.ThreadID)
		if t.localFinish() && t.r.FollowTitle != nil {
			if follow := t.r.FollowTitle(); follow != nil {
				follow(ctx, t.p.ThreadID)
			}
		}
	}
}
