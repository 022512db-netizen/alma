// Lifecycle slice C: the finalize window of a Go turn is Go's.
//
// Go writes finalizeTurn's row update before /turn/finish (finalize.go); no
// stop may land between that write and the finish (postmortem 011/012: a
// stop there broadcasts its reset between the row and generation_completed).
// Until this slice Node opened the window (/turn/finalize) and deferred every
// stop of the thread until the finish returned. Now every stop of a Go turn
// asks Go first (StopGate: Go-served stops in-process, Node's stopGeneration
// through StopGatePath), and Go decides:
//
//   - the window is open: the stop waits until /turn/finish has returned and
//     answers "waited" (the turn is gone: the stop is the idle reset a stop
//     just after the finish is);
//   - otherwise the stop claims the turn ("claimed"): the window never opens,
//     so the turn's finalize stays Node's one tick, and the stop runs now;
//   - no such turn: "gone".
//
// The ingredients Node holds come with the begin (TurnPrepareResponse.
// FinalizeWindow); /turn/finalize is called (IngredientsOnly) only when the
// row has an unfinished tool part (a side-channel result), a Node tool
// changed the selections (Recall), or the begin carried no ingredients.
// Kill switch ALMA_NODE_TURN_FINALIZE_WINDOW=1: Node keeps the window.
package turns

import (
	"encoding/json"
	"log"
	"net/http"
	"os"
	"strings"
	"time"
)

const (
	// StopGatePath is Node's stop-gate call (one per stop of a live Go turn).
	StopGatePath = "/__alma_go/turn/stop-gate"
	// StopGateEnv hands Node the Go server's base URL.
	StopGateEnv = "ALMA_GO_TURN_STOP_GATE_URL"
)

// Stop gate answers.
const (
	StopGateClaimed = "claimed"
	StopGateWaited  = "waited"
	StopGateGone    = "gone"
)

// FinalizeWindowInGo is false under the kill switch.
func FinalizeWindowInGo() bool { return os.Getenv("ALMA_NODE_TURN_FINALIZE_WINDOW") != "1" }

// StopGateChildEnv sets StopGateEnv when Go streams the turns, writes their
// finalize and holds the window.
func StopGateChildEnv(env []string, goTurns bool, url string) []string {
	out := env[:0:0]
	for _, kv := range env {
		if !strings.HasPrefix(kv, StopGateEnv+"=") {
			out = append(out, kv)
		}
	}
	if goTurns && finalizeInGo() && FinalizeWindowInGo() {
		out = append(out, StopGateEnv+"="+url)
	}
	return out
}

// finWindowHold bounds how long a stop waits on an open window (Node's
// FINALIZE_HOLD_MS); a var so tests can shorten it.
var finWindowHold = 15 * time.Second

// openFinalizeWindow opens the turn's finalize window; false = a stop
// claimed or aborted the turn first (Node finalizes).
func (t *turn) openFinalizeWindow() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.aborted || t.stopClaimed {
		return false
	}
	if t.finWin == nil {
		t.finWin = make(chan struct{})
	}
	return true
}

// closeFinalizeWindow releases the stops waiting on the window (after
// /turn/finish returned). Idempotent.
func (t *turn) closeFinalizeWindow() {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.finWin != nil && !t.finClosed {
		t.finClosed = true
		close(t.finWin)
	}
}

// ThreadLive: a turn of threadID is still in the runner, streaming or in
// its finalize window (threads' entry claim, G7 4.3 step 2: Node's send
// waits on such a turn's stop gate before its user row, so Go's entry
// leaves the send to Node).
func (r *Runner) ThreadLive(threadID string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, t := range r.turns {
		if t.p.ThreadID == threadID {
			return true
		}
	}
	return false
}

// WaitThreadIdle waits up to d for every turn of threadID to leave the
// runner (its end written, the rest of its finish running); true: none is
// left. Node's send awaits such a turn's finalize the same way
// (goTurnBridge.stopGate) before the steer fold and its claim.
func (r *Runner) WaitThreadIdle(threadID string, d time.Duration) bool {
	deadline := time.Now().Add(d)
	for r.ThreadLive(threadID) {
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(5 * time.Millisecond)
	}
	return true
}

// StopGate is asked before every stop of turnID (see the package comment):
// StopGateClaimed, StopGateWaited or StopGateGone.
func (r *Runner) StopGate(turnID string) string {
	r.mu.Lock()
	t := r.turns[turnID]
	r.mu.Unlock()
	if t == nil {
		return StopGateGone
	}
	if t.p.FinalizeWindow == nil {
		return StopGateClaimed // Node's window (kill switch): Node defers the stop itself
	}
	t.mu.Lock()
	win := t.finWin
	if win == nil {
		t.stopClaimed = true
		t.mu.Unlock()
		log.Printf("[turns] turn %s: stop claimed before its finalize window (Node finalizes)", turnID)
		return StopGateClaimed
	}
	t.mu.Unlock()
	timer := time.NewTimer(finWindowHold)
	defer timer.Stop()
	select {
	case <-win:
		log.Printf("[turns] turn %s: stop waited for its finalize window", turnID)
	case <-timer.C:
		log.Printf("[turns] turn %s: finalize window had no finish in %v — releasing its stop", turnID, finWindowHold)
	}
	return StopGateWaited
}

// ServeStopGate is StopGatePath: {turnIds} → {results: {turnId: answer}}.
// Every turn is gated at once (a thread may have a superseded turn still
// finishing beside its live one).
func (r *Runner) ServeStopGate(w http.ResponseWriter, req *http.Request) {
	var body struct {
		TurnIDs []string `json:"turnIds"`
	}
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil || len(body.TurnIDs) == 0 {
		http.Error(w, `{"error":"turnIds is required"}`, http.StatusBadRequest)
		return
	}
	type res struct {
		id, answer string
	}
	ch := make(chan res, len(body.TurnIDs))
	for _, id := range body.TurnIDs {
		go func(id string) { ch <- res{id, r.StopGate(id)} }(id)
	}
	results := map[string]string{}
	for range body.TurnIDs {
		x := <-ch
		results[x.id] = x.answer
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"results": results})
}
