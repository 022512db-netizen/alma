package threads

// G7 (d): a stop while the idle driver prepares a Node-less turn
// (idleturn.go). Node's prepareTurn registers the turn's generation
// (activeGenerations.set) before its long awaits, so a stop that arrives
// while Node prepares closes that generation (stopGeneration's
// closeGenerationContext branch): isGenerating false, thread_generating
// and generation_stopped, and the prepare that resumes finds its
// controller aborted — markGenerating is skipped and the turn ends before
// streaming, the user row kept.
//
// Go's idle driver registers the generation only once the build is done,
// so the thread holds just Go's claim meanwhile. Before this, a stop then
// went to Node — waking it — and Node, finding no generation in Go's
// registry, took the reset path; the build went on and the turn streamed
// as if no stop had been pressed. Now the stop is Go's: the preparation is
// marked stopped (the build's early isGenerating write is skipped if it
// has not run, its context cancelled if it has), the stop's writes and
// broadcasts go out as Node's, and the driver drops what it built, ends
// the claim and starts nothing.
//
// Stops reach it from any client: one Go's hub serves alone
// (onLocalFrame), one whose frames the driver holds (onLocalMessage, when
// nothing is queued before it), and one on an attached Node's path
// (intercept / serve).
//
// Kill switch: ALMA_NODE_PREP_STOP=1.

import (
	"context"
	"encoding/json"
	"log"
	"os"
	"sync"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

func prepStopInGo() bool { return os.Getenv("ALMA_NODE_PREP_STOP") != "1" }

// idlePrep is one idle send being prepared.
type idlePrep struct {
	claimID string
	cancel  context.CancelFunc

	mu      sync.Mutex
	marked  bool // the build's isGenerating write ran
	stopped bool
}

// guard runs the build's isGenerating write unless the preparation was
// stopped; false: stopped, nothing written.
func (p *idlePrep) guard(mark func()) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.stopped {
		return false
	}
	mark()
	p.marked = true
	return true
}

func (p *idlePrep) wasStopped() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.stopped
}

// beginPrep records threadID's preparation; end removes it.
func (s *Service) beginPrep(threadID, claimID string, cancel context.CancelFunc) (p *idlePrep, end func()) {
	p = &idlePrep{claimID: claimID, cancel: cancel}
	s.preps.Store(threadID, p)
	return p, func() { s.preps.CompareAndDelete(threadID, p) }
}

// preparing reports whether a stop for threadID is the idle driver's.
func (s *Service) preparing(threadID string) bool {
	if !prepStopInGo() {
		return false
	}
	_, ok := s.preps.Load(threadID)
	return ok
}

// Preparing reports whether the idle driver is preparing a Node-less turn
// of threadID (G27: a GET of the thread then is Go's, as during the turn).
func (s *Service) Preparing(threadID string) bool {
	_, ok := s.preps.Load(threadID)
	return ok
}

// stopPrep serves a stop for a thread the idle driver prepares; false: no
// such preparation (the caller goes on as before). A second stop is the
// reset path Node takes once the generation is gone.
func (s *Service) stopPrep(threadID string) bool {
	if !prepStopInGo() || s.ctl == nil {
		return false
	}
	v, ok := s.preps.Load(threadID)
	if !ok {
		return false
	}
	p := v.(*idlePrep)
	p.mu.Lock()
	again, marked := p.stopped, p.marked
	p.stopped = true
	p.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), controlTimeout)
	defer cancel()
	if again {
		s.resetStop(ctx, threadID)
		return true
	}
	if marked {
		// The build is past its first write: its reads and model calls
		// (analyses, memory, prompt) end here. Before it, the title it
		// schedules keeps its context; the guard stops the build.
		p.cancel()
	}
	if db := s.ctl.DB; db != nil && db() != nil {
		now := time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
		if _, err := db().ExecContext(ctx, `UPDATE chat_threads SET is_generating = 0, updated_at = ? WHERE id = ?`, now, threadID); err != nil {
			log.Printf("[genctl] thread %s: is_generating: %v", threadID, err)
		}
	}
	if err := s.Broadcast(ctx, "thread_generating", map[string]any{"id": threadID, "isGenerating": false}, nil); err != nil {
		log.Printf("[genctl] thread %s: thread_generating: %v", threadID, err)
	}
	if err := s.Broadcast(ctx, "generation_stopped", map[string]any{"threadId": threadID}, nil); err != nil {
		log.Printf("[genctl] thread %s: generation_stopped: %v", threadID, err)
	}
	log.Printf("[genctl] thread %s: stop during the prepare of send %s served in Go (no turn started), Node not woken", threadID, p.claimID)
	return true
}

// heldStop serves, out of the driver's queue, a stop the client sent while
// its own send is prepared — only with nothing queued before it, so it
// never overtakes an earlier frame. Called with st.amu held.
func (s *Service) heldStop(st *clientState, msg []byte) bool {
	if len(st.aq) > 0 || !prepStopInGo() {
		return false
	}
	var f localFrame
	if err := json.Unmarshal(msg, &f); err != nil || f.Type != "stop_generation" || f.Data == nil || jsonx.Truthy(f.Data.ExpectedCronGeneration) {
		return false
	}
	tid, ok := f.Data.ThreadID.(string)
	if !ok || !s.preparing(tid) {
		return false
	}
	go s.stopPrep(tid)
	return true
}
