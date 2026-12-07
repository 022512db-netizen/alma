package turns

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/genreg"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/nodebridge"
)

type localRetryRig struct {
	tr      *turn
	th      *recThreads
	mu      sync.Mutex
	fixed   []string // rowID|text
	dropped []string // threadID|rowID
	retries []nodebridge.TurnRetryState
	next    func(st nodebridge.TurnRetryState) (*nodebridge.TurnPrepareResponse, string)
	retaken []string
	gen     *genreg.Registry
}

// localRetryTurn is a Node-less turn of a Go-held generation whose retry
// shell is Go's: the hooks record what they are asked.
func localRetryTurn(t *testing.T) *localRetryRig {
	t.Helper()
	tr, th, _, _, _ := localFinishTurn(t)
	rig := &localRetryRig{tr: tr, th: th, gen: &genreg.Registry{}}
	rig.gen.NodeSetGen("th", 7)
	if !rig.gen.GoOwnGen("th", "tu", 7) {
		t.Fatal("setup")
	}
	r := tr.r
	r.turns = map[string]*turn{"tu": tr}
	r.GenEntry = func(threadID string) (string, string, bool) {
		e, ok := rig.gen.Get(threadID)
		return e.Owner, e.TurnID, ok
	}
	r.FixStuck = func(_ context.Context, rowID, text string) *jsonx.Object {
		rig.mu.Lock()
		rig.fixed = append(rig.fixed, rowID+"|"+text)
		rig.mu.Unlock()
		o := jsonx.NewObject()
		o.Set("id", rowID)
		return o
	}
	r.DiscardFailed = func(_ context.Context, threadID, rowID string) *jsonx.Object {
		rig.mu.Lock()
		rig.dropped = append(rig.dropped, threadID+"|"+rowID)
		rig.mu.Unlock()
		o := jsonx.NewObject()
		o.Set("id", threadID)
		return o
	}
	r.LocalRetry = func(_ context.Context, threadID string, st nodebridge.TurnRetryState) (*nodebridge.TurnPrepareResponse, string) {
		rig.mu.Lock()
		rig.retries = append(rig.retries, st)
		next := rig.next
		rig.mu.Unlock()
		if next == nil {
			return nil, "no next"
		}
		return next(st)
	}
	r.RetakeGen = func(threadID, oldTurn, newTurn string) bool {
		rig.mu.Lock()
		rig.retaken = append(rig.retaken, oldTurn+">"+newTurn)
		rig.mu.Unlock()
		return rig.gen.Retake(threadID, oldTurn, newTurn)
	}
	tr.p.GoEntered = &nodebridge.TurnEnteredFacts{Model: "p:m"}
	return rig
}

func (rig *localRetryRig) finish(e *nodebridge.TurnError) *nodebridge.TurnFinishResponse {
	resp, err := (localBridge{rig.tr}).TurnFinish(context.Background(), nodebridge.TurnFinishRequest{Error: e})
	if err != nil {
		panic(err)
	}
	return resp
}

// TestLocalRetryRetryable (G25): a retryable error is finalizeTurnError's
// cleanup (the stuck tool states, message_updated), then the shell's
// retry: no end state, no generation_error, the counts and the backoff.
func TestLocalRetryRetryable(t *testing.T) {
	rig := localRetryTurn(t)
	buf := captureLog(t)
	resp := rig.finish(&nodebridge.TurnError{Name: "Error", Message: "429 rate limit", StatusCode: 429})
	if resp.EndState != "" || len(resp.GenerationError) > 0 {
		t.Fatal("a retry ends nothing", resp)
	}
	plan := rig.tr.localRetry
	if plan == nil || plan.next.Attempt != 1 || plan.next.Failures != 1 || plan.next.Progressed || plan.wait != time.Second {
		t.Fatalf("plan %+v", plan)
	}
	if strings.Join(rig.fixed, ",") != "th--a|Generation failed" || rig.th.types() != "message_updated" || len(rig.dropped) != 0 {
		t.Fatal(rig.fixed, rig.th.types(), rig.dropped)
	}
	out := buf.String()
	for _, want := range []string{"[RETRY] retryable error (429 rate limit), retry attempt 1/6 (1 failure(s) this turn)", "[RETRY] Waiting 1000ms before retry..."} {
		if !strings.Contains(out, want) {
			t.Fatal(want, out)
		}
	}
	if strings.Contains(out, "gap:") {
		t.Fatal(out)
	}

	// A row with a finished tool step: the next attempt is a new streak.
	rig2 := localRetryTurn(t)
	rig2.tr.wroteStep.Store(true)
	rig2.tr.retryState = nodebridge.TurnRetryState{Attempt: 2, Failures: 3}
	rig2.finish(&nodebridge.TurnError{Name: "Error", Message: "boom", StatusCode: 503, ResponseHeaders: map[string]string{"retry-after": "7"}})
	if p := rig2.tr.localRetry; p == nil || !p.next.Progressed || p.next.Attempt != 3 || p.next.Failures != 4 || p.wait != 7*time.Second {
		t.Fatalf("plan %+v", p)
	}

	// The budget spent: the give-up's end state and generation_error.
	rig3 := localRetryTurn(t)
	rig3.tr.retryState = nodebridge.TurnRetryState{Attempt: 5, Failures: 5}
	resp = rig3.finish(&nodebridge.TurnError{Name: "Error", Message: "503 overloaded"})
	if rig3.tr.localRetry != nil || resp.EndState != "local:tu" {
		t.Fatal("given up", resp)
	}
	if g := string(resp.GenerationError); !strings.Contains(g, `"error":"Generation failed after 6 retries: 503 overloaded"`) {
		t.Fatal(g)
	}
}

// TestLocalRetryEmpty: an empty stream's row is discarded (message_deleted,
// thread_updated) and retried after 500 ms; the third gives up, an
// automated turn's notice after its generation_error.
func TestLocalRetryEmpty(t *testing.T) {
	rig := localRetryTurn(t)
	rig.finish(&nodebridge.TurnError{Name: "Error", Message: "LLM_EMPTY_STREAM"})
	if p := rig.tr.localRetry; p == nil || p.next.Empty != 1 || p.wait != emptyRetryDelay {
		t.Fatalf("plan %+v", p)
	}
	if rig.th.types() != "message_updated,message_deleted,thread_updated" || strings.Join(rig.dropped, ",") != "th|th--a" {
		t.Fatal(rig.th.types(), rig.dropped)
	}
	if !strings.Contains(rig.th.sent[1].data, `"id":"th--a"`) || !strings.Contains(rig.th.sent[1].data, `"threadId":"th"`) {
		t.Fatal(rig.th.sent[1].data)
	}

	rig2 := localRetryTurn(t)
	rig2.tr.p.GoEntered = &nodebridge.TurnEnteredFacts{Model: "p:m", Source: "cron", HasSource: true}
	rig2.tr.retryState = nodebridge.TurnRetryState{Empty: 2}
	resp := rig2.finish(&nodebridge.TurnError{Name: "Error", Message: "LLM_EMPTY_STREAM"})
	if rig2.tr.localRetry != nil || resp.EndState != "local:tu" || !rig2.tr.localNoticeLate || rig2.tr.localNotice == nil {
		t.Fatal("given up with the notice late", resp)
	}
	if g := string(resp.GenerationError); !strings.Contains(g, "LLM returned empty response after multiple retries") || !strings.Contains(g, `"source":"cron"`) {
		t.Fatal(g)
	}
	if !strings.Contains(rig2.tr.localNotice.String(), "The model returned an empty response after multiple retries.") {
		t.Fatal(rig2.tr.localNotice.String())
	}
}

// TestLocalRetryNotRetried: a non-retryable error, a taken-over thread and
// the kill switch end the turn as before.
func TestLocalRetryNotRetried(t *testing.T) {
	rig := localRetryTurn(t)
	resp := rig.finish(&nodebridge.TurnError{Name: "Error", Message: "invalid api key", StatusCode: 401})
	if rig.tr.localRetry != nil || resp.EndState != "local:tu" || len(resp.GenerationError) == 0 || len(rig.fixed) != 1 {
		t.Fatal("ends with its error, after the cleanup", resp, rig.fixed)
	}
	rig2 := localRetryTurn(t)
	rig2.tr.r.GenEntry = func(string) (string, string, bool) { return genreg.OwnerGo, "newer", true }
	resp = rig2.finish(&nodebridge.TurnError{Name: "Error", Message: "429"})
	if rig2.tr.localRetry != nil || resp.EndState != "" || len(resp.GenerationError) > 0 {
		t.Fatal("taken over: nothing", resp)
	}
	t.Setenv("ALMA_NODE_LOCAL_RETRY", "1")
	rig3 := localRetryTurn(t)
	resp = rig3.finish(&nodebridge.TurnError{Name: "Error", Message: "429"})
	if rig3.tr.localRetry != nil || resp.EndState != "local:tu" || len(rig3.fixed) != 0 {
		t.Fatal("kill switch", resp)
	}
}

// TestLocalRetryContinue: after the wait the next attempt is built from the
// plan's counts and takes the generation over; a stop during the wait ends
// the shell; a next attempt that cannot be built ends the turn with the
// failed attempt's error.
func TestLocalRetryContinue(t *testing.T) {
	old := emptyRetryDelay
	emptyRetryDelay = 10 * time.Millisecond
	t.Cleanup(func() { emptyRetryDelay = old })

	rig := localRetryTurn(t)
	rig.finish(&nodebridge.TurnError{Name: "Error", Message: "LLM_EMPTY_STREAM"})
	rig.next = func(st nodebridge.TurnRetryState) (*nodebridge.TurnPrepareResponse, string) {
		return nil, "claim refused here" // a built request whose claim fails is below
	}
	rig.tr.r.EndGen = func(threadID, turnID string) bool { _, ok := rig.gen.EndGoTurn(threadID, turnID); return ok }
	if _, err := rig.tr.r.DB().Exec(`CREATE TABLE chat_threads (id TEXT PRIMARY KEY, is_generating INTEGER, updated_at TEXT); INSERT INTO chat_threads VALUES ('th', 1, '')`); err != nil {
		t.Fatal(err)
	}
	rig.tr.r.continueLocal(rig.tr)
	if len(rig.retries) != 1 || rig.retries[0].Empty != 1 {
		t.Fatal(rig.retries)
	}
	if !strings.Contains(rig.th.types(), "generation_error") {
		t.Fatal("not built: the failed attempt's error ends it", rig.th.types())
	}
	if _, held := rig.gen.Get("th"); held {
		t.Fatal("the generation was ended")
	}

	// A stop during the wait.
	rig2 := localRetryTurn(t)
	rig2.finish(&nodebridge.TurnError{Name: "Error", Message: "429"})
	rig2.tr.localRetry.wait = 5 * time.Second
	done := make(chan struct{})
	go func() { rig2.tr.r.continueLocal(rig2.tr); close(done) }()
	time.Sleep(20 * time.Millisecond)
	if !rig2.tr.r.StopLocal("tu") {
		t.Fatal("the stop finds the turn in its backoff")
	}
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("the backoff did not end on the stop")
	}
	if len(rig2.retries) != 0 {
		t.Fatal("retried after a stop")
	}

	// The claim: RetakeGen moves the entry; a stop of the old turn is the
	// new one's.
	rig3 := localRetryTurn(t)
	rig3.finish(&nodebridge.TurnError{Name: "Error", Message: "LLM_EMPTY_STREAM"})
	r := rig3.tr.r
	claimed := r.claimFor(rig3.tr, "tu2")
	if !claimed || rig3.tr.retakenBy != "tu2" {
		t.Fatal("claim")
	}
	if e, _ := rig3.gen.Get("th"); e.TurnID != "tu2" {
		t.Fatal(e)
	}
	nt := nodeLessTurn(t, nil, "")
	nt.p.TurnID = "tu2"
	r.turns["tu2"] = nt
	if !r.StopLocal("tu") || !nt.isAborted() || rig3.tr.isAborted() {
		t.Fatal("the old turn's stop is the new attempt's")
	}
	// An aborted turn's claim is refused and moves nothing.
	rig4 := localRetryTurn(t)
	rig4.tr.abort()
	if rig4.tr.r.claimFor(rig4.tr, "tu2") {
		t.Fatal("an aborted turn's retry claimed the generation")
	}
	if e, _ := rig4.gen.Get("th"); e.TurnID != "tu" {
		t.Fatal(e)
	}
}

// TestLocalRetryCaptured: a retryable captured stream error (a plain value)
// is thrown for the shell as new Error(formatGenerationError(value)): the
// cleanup on the outcome's row, the usage at once, no completion, a retry.
func TestLocalRetryCaptured(t *testing.T) {
	rig := localRetryTurn(t)
	buf := captureLog(t)
	o := &nodebridge.TurnOutcome{MessageStorageID: "th--b", TotalUsage: usageJSON(100)}
	captured := &nodebridge.TurnError{Value: []byte(`{"error":{"message":"overloaded","code":529}}`)}
	resp, err := (localBridge{rig.tr}).TurnFinish(context.Background(), nodebridge.TurnFinishRequest{Outcome: o, CapturedError: captured})
	if err != nil || resp.EndState != "" || len(resp.GenerationError) > 0 || len(resp.Completed) > 0 || resp.ContextUsage != nil {
		t.Fatal(resp, err)
	}
	if rig.tr.localRetry == nil {
		t.Fatal("not retried")
	}
	if !strings.Contains(buf.String(), "[Retry] Captured stream error is retryable, throwing for retry with backoff") {
		t.Fatal(buf.String())
	}
	if strings.Join(rig.fixed, ",") != "th--b|Generation failed" {
		t.Fatal(rig.fixed)
	}
	if ty := rig.th.types(); !strings.Contains(ty, "context_usage_update") || strings.Contains(ty, "generation_error") || strings.Contains(ty, "generation_completed") {
		t.Fatal(ty)
	}
}
