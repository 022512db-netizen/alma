// go-bridge(turn-touch): the streaming row Go writes (streamrow.go) no
// longer asks Node first on every write.
//
// The `touch` op answered three things: whether Node aborted the turn, the
// parts Node queued to splice into the message (send-photo's
// pendingMessagePartInjections), and — as a side effect — it reset the
// bridged turn's idle timer. Node already pushes the abort (turn_aborted,
// on the same socket, before anything else it does for the stop), and now
// pushes turn_injected whenever it queues a part for the turn's row
// (GoTurnBridge.injected), so Go skips the touch while:
//   - the turn's prepare answer said Node pushes both (touchPush);
//   - no turn_injected came since the last touch;
//   - the last touch is under touchKeepalive old (Node's idle timer is 30
//     minutes; a touch a minute keeps it far from firing).
//
// The first streaming row always touches (the turn is known to Node and
// its injected parts are read once); a tool's /turn/tool or /turn/bash
// answer carries the parts queued during the tool, as before. A touch that
// fails makes the next row touch again.
// Kill switch: ALMA_NODE_TURN_TOUCH=1 touches every row, as before.
package turns

import (
	"log"
	"os"
	"time"
)

// touchKeepalive is how long a streaming row may go without a touch (a var
// so tests can shorten it).
var touchKeepalive = time.Minute

func touchInGo() bool { return os.Getenv("ALMA_NODE_TURN_TOUCH") != "1" }

// Injected marks that Node queued parts for the turn's message
// (turn_injected): the next streaming row touches to read them.
func (r *Runner) Injected(turnID string) {
	r.mu.Lock()
	t := r.turns[turnID]
	r.mu.Unlock()
	if t == nil {
		return
	}
	t.mu.Lock()
	t.injectPending = true
	t.mu.Unlock()
}

// skipTouch reports whether this streaming row may go without a touch.
func (t *turn) skipTouch() bool {
	if !touchInGo() || !t.p.TouchPush {
		return false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.injectPending || t.lastTouch.IsZero() || time.Since(t.lastTouch) >= touchKeepalive {
		return false
	}
	if !t.touchSkipLogged {
		t.touchSkipLogged = true
		log.Printf("[turn-touch] turn %s: stream row touch answered in Go", t.p.TurnID)
	}
	return true
}

// touching records a touch about to be sent: an injection pushed while it
// is in flight makes the next row touch again.
func (t *turn) touching() {
	t.mu.Lock()
	t.injectPending = false
	t.lastTouch = time.Now()
	t.mu.Unlock()
}
