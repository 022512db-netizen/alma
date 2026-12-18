package turns

// Lifecycle slice D1 (PLAN.md "Lifecycle slice D: the finish"): the retry
// shell of generateChatResponse (executeWithRetry) for a Go turn's empty
// stream or retryable error. Go keeps the empty-stream count, the
// GenerationRetryBudget (electron/services/generationRetryBudget.ts) and the
// backoff; Node runs each of the shell's steps when Go asks (/turn/retry):
// the give-up, the controller reset before a backoff, and after the wait
// the shell's checks, the history refresh and the next attempt, which comes
// back as a new turn_run carrying the counts. Token-limit compaction and the
// image / thinking-binding rejection retries stay Node's shell (the finish
// adopts, with the counts). ALMA_NODE_TURN_RETRY=1, or the slice's
// ALMA_NODE_TURN_FINISH=1, leaves every retry to Node's shell.

import (
	"context"
	"log"
	"math"
	"os"
	"strconv"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/nodebridge"
)

func retryInGo() bool {
	return os.Getenv("ALMA_NODE_TURN_RETRY") != "1" && os.Getenv("ALMA_NODE_TURN_FINISH") != "1"
}

// retrier is the bridge's /turn/retry (nodebridge.Client).
type retrier interface {
	TurnRetry(ctx context.Context, req nodebridge.TurnRetryRequest) (*nodebridge.TurnRetryResponse, error)
}

// The shell's constants (server.ts MAX_EMPTY_STREAM_RETRIES and its 500 ms
// pause; generationRetryBudget.ts).
const (
	maxEmptyStreamRetries = 3
	retryMax              = 6  // GENERATION_RETRY_MAX: failures in a row
	retryTotalMax         = 24 // GENERATION_RETRY_TOTAL_MAX: failures in one turn
	retryBaseDelayMs      = 1000.0
	retryMaxDelayMs       = 30000.0
	retryAfterCapMs       = 60000.0
)

// emptyRetryDelay is the shell's pause before an empty stream's retry (a
// var so tests can shorten it).
var emptyRetryDelay = 500 * time.Millisecond

// retryStateFrom is the counts a turn starts with: a retry attempt's (its
// failed attempt persisted work: a new streak, retryBudget.progressed()).
func retryStateFrom(p *nodebridge.TurnPrepareResponse) nodebridge.TurnRetryState {
	if p.Retry == nil {
		return nodebridge.TurnRetryState{}
	}
	st := *p.Retry
	if st.Progressed {
		st.Attempt = 0
	}
	st.Progressed = false
	return st
}

// budgetFail is GenerationRetryBudget.fail: false = the budget is spent.
func budgetFail(st *nodebridge.TurnRetryState) bool {
	st.Attempt++
	st.Failures++
	return st.Attempt < retryMax && st.Failures < retryTotalMax
}

// backoffMs is GenerationRetryBudget.backoffMs: 1 s, 2 s, 4 s, … capped at 30 s.
func backoffMs(st nodebridge.TurnRetryState) float64 {
	n := max(1, st.Attempt)
	return math.Min(retryBaseDelayMs*math.Pow(2, float64(n-1)), retryMaxDelayMs)
}

// retryDelayMs is the shell's wait: the backoff, or a provider's Retry-After
// when longer, capped at 60 s.
func retryDelayMs(st nodebridge.TurnRetryState, retryAfter *float64) float64 {
	backoff := backoffMs(st)
	if retryAfter == nil {
		return backoff
	}
	return math.Min(math.Max(*retryAfter, backoff), retryAfterCapMs)
}

// jsMs prints a millisecond count as a JS template literal does.
func jsMs(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }

// genReserver is threads.Service's ReserveGeneration (lifecycle endgame F1).
type genReserver interface {
	ReserveGeneration(threadID string) uint64
}

// runRetry runs the retry the finish handed Go (fr.Retry), after the failed
// turn ended (its registry entry is Node's again, as when Node's shell runs
// the backoff). st is the turn's counts before this failure.
//
// G7 (c) part 2: gerr is the failed attempt's error when Go agreed with
// Node's branch for it; the giveup step carries Go's generation_error.
//
// wrote: the failed attempt's row carried a finished tool step (the next
// attempt's progressed, as RetryAttempt is told it).
func (r *Runner) runRetry(p *nodebridge.TurnPrepareResponse, st nodebridge.TurnRetryState, fr *nodebridge.TurnFinishResponse, push bool, gerr *nodebridge.TurnError, wrote bool) {
	threadID := p.ThreadID
	rt, ok := r.Bridge.(retrier)
	if !ok && !push {
		log.Printf("[turns] thread %s: retry %s without the bridge's /turn/retry", threadID, fr.RetryID)
		return
	}
	call := func(op string) (*nodebridge.TurnRetryResponse, bool) {
		ctx, cancel := context.WithTimeout(context.Background(), bridgeCallTimeout)
		defer cancel()
		s := st
		req := nodebridge.TurnRetryRequest{RetryID: fr.RetryID, Op: op, RetryState: &s}
		if op == nodebridge.RetryOpGiveUp && gerr != nil && retryShellInGo() {
			if o, why := giveUpPayload(p, gerr, fr.Retry, s.Attempt); o != nil {
				req.GenerationError = jsonx.Marshal(o)
			} else {
				log.Printf("[GoRetry] thread %s: giveup generation_error not built in Go (%s)", threadID, why)
			}
		}
		// Lifecycle endgame F1: the reset's controller is for a generation Go minted.
		if g, ok := r.Starter.(genReserver); ok && op == nodebridge.RetryOpReset {
			req.Gid = g.ReserveGeneration(threadID)
		}
		resp, err := r.turnRetry(ctx, push, rt, req)
		if err != nil {
			log.Printf("[turns] thread %s: retry %s %s failed: %v", threadID, fr.RetryID, op, err)
			return nil, false
		}
		return resp, true
	}
	// A reset Node refused or never answered left the turn held: Node
	// would stop it only after its retry hold (two minutes), the thread
	// showing as generating all that time (Discord: jujuxia). Give up at
	// once instead, so the turn ends with its error.
	giveUpAfter := func(op string) {
		log.Printf("[turns] thread %s: retry %s giving up after its %s failed", threadID, fr.RetryID, op)
		call(nodebridge.RetryOpGiveUp)
	}
	var wait time.Duration
	var attempt, maxAttempts int
	switch fr.Retry {
	case nodebridge.RetryEmpty:
		st.Empty++
		log.Printf("[RETRY] LLM returned empty stream, retry attempt %d/%d", st.Empty, maxEmptyStreamRetries)
		if st.Empty >= maxEmptyStreamRetries {
			log.Printf("[RETRY] Max retries (%d) exceeded for empty stream", maxEmptyStreamRetries)
			call(nodebridge.RetryOpGiveUp)
			return
		}
		wait = emptyRetryDelay
		attempt, maxAttempts = st.Empty+1, maxEmptyStreamRetries
	case nodebridge.RetryRetryable:
		canRetry := budgetFail(&st)
		log.Printf("[RETRY] %s, retry attempt %d/%d (%d failure(s) this turn)%s",
			fr.ErrorType, st.Attempt, retryMax, st.Failures, retryDiagSuffix(gerr, wrote, false, false))
		if !canRetry {
			log.Printf("[RETRY] Retries exhausted (%d in a row, %d this turn) for %s", st.Attempt, st.Failures, fr.ErrorType)
			call(nodebridge.RetryOpGiveUp)
			return
		}
		delay := retryDelayMs(st, fr.RetryAfterMs)
		// The reset first: a stop from here on finds the retry's controller.
		resp, ok := call(nodebridge.RetryOpReset)
		if !ok {
			giveUpAfter(nodebridge.RetryOpReset)
			return
		}
		if resp.Stopped {
			return
		}
		suffix := ""
		if fr.RetryAfterMs != nil {
			suffix = " (Retry-After: " + jsMs(*fr.RetryAfterMs) + "ms)"
		}
		log.Printf("[RETRY] Waiting %sms before retry...%s", jsMs(delay), suffix)
		wait = time.Duration(delay * float64(time.Millisecond))
		attempt, maxAttempts = st.Attempt+1, retryMax
	default:
		log.Printf("[turns] thread %s: unknown retry %q, giving up", threadID, fr.Retry)
		call(nodebridge.RetryOpGiveUp)
		return
	}
	code, msg := retryTurnErrorInfo(gerr, fr.Retry, fr.ErrorType)
	r.broadcastRetryStatus(threadID, retryStatusPayload(
		threadID, attempt, maxAttempts, code, msg, wait.Milliseconds(), time.Now(), retryLayerTurn,
	))
	timer := time.NewTimer(wait)
	<-timer.C
	// The next attempt's facts are this one's (none when Go did not enter
	// the send: a stale chain's must not carry over).
	if p.GoEntered != nil {
		r.retryFacts.Store(threadID, p.GoEntered)
		if r.RetryAttempt != nil {
			// retryAttempt's progressed: a retryable failure whose folded-in
			// row finished a tool step (an empty stream's bubble is discarded).
			next := st
			next.Progressed = fr.Retry == nodebridge.RetryRetryable && wrote
			r.RetryAttempt(threadID, next)
		}
	} else {
		r.retryFacts.Delete(threadID)
	}
	resp, ok := call(nodebridge.RetryOpAttempt)
	switch {
	case !ok:
	case resp.Stopped:
		log.Printf("[turns] thread %s: retry %s ended: the turn was stopped", threadID, fr.RetryID)
	case resp.TurnID != "":
		log.Printf("[turns] thread %s: retry %s goes on in go turn %s", threadID, fr.RetryID, resp.TurnID)
	default:
		log.Printf("[turns] thread %s: retry %s goes on in Node", threadID, fr.RetryID)
	}
}
