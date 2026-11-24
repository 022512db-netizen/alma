//go:build contract

package contract

import (
	"encoding/json"
	"net/http"
	"os"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// Lifecycle slice D (PLAN.md "Lifecycle slice D: the finish"): a Go turn's
// finish moves to Go piece by piece. Before any piece changes behaviour,
// these goldens pin the finish paths, recorded in node mode twice
// (identical): a normal finish, an error before any output, an error after
// output (the captured stream error finalizeTurn reports), retry then
// success (the retry shell's backoff), retry then give up (the empty-stream
// give-up) and a user stop mid-stream.
//
// Projection: b23Rec's control sequence, plus the end-state fields slice D
// moves: generation_completed's keys and usage, generation_error's payload
// (stack, thread, provider and tag normalized), and the context usage the
// finish broadcasts (distinct totalTokens/contextWindow pairs).

// lifecycleD2InGo: a Go turn's finish leaves its end state to Go.
func lifecycleD2InGo() bool {
	return b24Turns() && os.Getenv("ALMA_NODE_TURN_END_STATE") != "1" && os.Getenv("ALMA_NODE_TURN_FINISH") != "1"
}

// lifecycleD3InGo: with its end state, a Go turn's finish leaves the
// completion and the context usage to Go.
func lifecycleD3InGo() bool {
	return lifecycleD2InGo() && os.Getenv("ALMA_NODE_TURN_COMPLETED") != "1"
}

// lifecycleD4InGo: a Go turn's terminal error end (the end state, then
// generation_error) is Go's.
func lifecycleD4InGo() bool {
	return lifecycleD2InGo() && os.Getenv("ALMA_NODE_TURN_ERROR_END") != "1"
}

// lcdUsage fixes the mock's token counts (by default derived from the
// prompt's length, which moves by a token between runs).
var lcdUsage = &mockllm.Usage{Input: 9000, Output: 7, CachedInput: 1000}

// lcdRec records one scenario.
type lcdRec struct {
	*b23Rec
	tid, provider, tag string
}

func lcdSetup(t *testing.T, tag string) (*lcdRec, *mockllm.Server, string, *ctWS) {
	t.Helper()
	c, llm, model, ws, r := b28Setup(t)
	tid := str(ctThread(t, c, map[string]any{"model": model})["id"])
	r.n.add(tid)
	provider, _, _ := strings.Cut(model, ":")
	return &lcdRec{b23Rec: r, tid: tid, provider: provider, tag: tag}, llm, model, ws
}

// lcdResetAt: a rate-limit error's details carry when it resets (now plus
// the provider's Retry-After).
var lcdResetAt = regexp.MustCompile(`"resetAt":"[^"]*"`)

func (r *lcdRec) norm(s string) string {
	s = turnCutStack.ReplaceAllString(s, "")
	s = lcdResetAt.ReplaceAllString(s, `"resetAt":"<time>"`)
	s = strings.ReplaceAll(s, r.tid, "<thread>")
	s = strings.ReplaceAll(s, r.provider, "<provider>")
	return strings.ReplaceAll(s, r.tag, "TAG")
}

// project is b23Rec.project with the end-state fields kept.
func (r *lcdRec) project(mark int) {
	var prev string
	var usage []string
	seen := map[string]bool{}
	// The API's total, from the turn's generation_completed: a step's
	// context_usage_update (Go's per-step gauge) comes before it.
	apiTotal := ""
	msgs := r.ws.since(mark)
	for _, m := range msgs {
		if str(m["type"]) == "generation_completed" && (dig(m, "data", "threadId") == r.tid || dig(m, "data", "id") == r.tid) {
			apiTotal = b23v(dig(m, "data", "usage", "totalTokens"))
		}
	}
	for _, m := range msgs {
		if dig(m, "data", "id") != r.tid && dig(m, "data", "threadId") != r.tid {
			continue
		}
		d, _ := m["data"].(map[string]any)
		s := r.proj(m)
		switch str(m["type"]) {
		case "generation_completed":
			u, _ := json.Marshal(d["usage"])
			s += " keys=" + strings.Join(sortedKeys(d), ",") + " usage=" + string(u)
		case "generation_error":
			v := map[string]any{}
			for k, x := range d {
				v[k] = x
			}
			b, _ := json.Marshal(v)
			s = "generation_error " + r.norm(string(b))
		case "context_overflow_detected":
			// In the ws order: it follows the end state (slice D3 keeps that).
			s = "context_overflow_detected totalTokens=" + b23v(d["totalTokens"]) + " contextWindow=" + b23v(d["contextWindow"]) +
				" willCompactOnNextRequest=" + b23v(d["willCompactOnNextRequest"])
		case "context_usage_update":
			// Without the API's usage it is an estimate of the history,
			// which moves with the prompt's length.
			total := "<estimate>"
			if v := b23v(d["totalTokens"]); v == apiTotal {
				total = v
			}
			k := "totalTokens=" + total + " contextWindow=" + b23v(d["contextWindow"])
			if !seen[k] {
				seen[k] = true
				usage = append(usage, k)
			}
		}
		if s == "" || s == prev {
			continue
		}
		prev = s
		r.line("  ws " + s)
	}
	sort.Strings(usage)
	for _, u := range usage {
		r.line("  usage " + u)
	}
}

func (r *lcdRec) requests(llm *mockllm.Server) int {
	n := 0
	for _, q := range llm.Requests() {
		if q.IsGeneration() && strings.Contains(q.LastUserText(), r.tag) {
			n++
		}
	}
	return n
}

// finish waits for the turn's end, the server idle and the finish's
// deferred broadcasts (context usage, title), then records it.
func (r *lcdRec) finish(t *testing.T, llm *mockllm.Server, mark int, label string) {
	t.Helper()
	turnEvents(t, r.ws, mark, r.tid)
	tfIdle(t, r.c, r.tid)
	time.Sleep(1500 * time.Millisecond)
	r.line(label)
	r.project(mark)
	r.rows(r.tid)
	r.line("  provider requests " + itoa(r.requests(llm)))
}

// TestCtLifecycleFinishNormal (golden lifecycle-finish-normal): a plain
// reply; finalizeTurn's message_updated, generation_completed with usage,
// thread_generating false and the context usage.
func TestCtLifecycleFinishNormal(t *testing.T) {
	r, llm, model, ws := lcdSetup(t, "ct-lcd-normal")
	llm.On(tfStream(r.tag), mockllm.Reply{Text: "a normal finish reply", Usage: lcdUsage})
	from := b25LogLen(t)
	// route: WS /ws/threads
	mark := generate(t, ws, r.tid, model, r.tag)
	r.finish(t, llm, mark, "normal finish")
	// Lifecycle slice D2: the end state is Go's (same broadcasts, same order).
	if b24HasLog(t) {
		needle := "[turn-finish] thread " + r.tid + ": end state written by Go"
		if lifecycleD2InGo() {
			eventually(t, 10*time.Second, "end state written by Go", func() bool { return b27Count(t, from, needle) == 1 })
		} else if k := b27Count(t, from, needle); k != 0 {
			t.Errorf("thread %s: %d %q line(s) with the end state left to Node", r.tid, k, needle)
		}
	}
	// Lifecycle endgame F1: the turn's generation is the one Go minted.
	lifecycleF1Check(t, from, r.tid, 1)
	// Lifecycle endgame F3: and Go deleted it at the end.
	lifecycleF3Check(t, from, r.tid, lifecycleD2InGo())
	// Lifecycle endgame F4: its finish and end state came as pushes.
	lifecycleF4Check(t, from, lifecycleD2InGo())
	// Lifecycle endgame F5: and its rows came as pushes.
	lifecycleF5Check(t, from)
	b31NoWarn(t, from, r.tid)
	goldenCompare(t, "lifecycle-finish-normal.golden.txt", r.lines)
	b28Clean(t)
}

// TestCtLifecycleFinishOverflow (golden lifecycle-finish-overflow): a reply
// whose usage overflows the window's usable part; finalizeTurn's
// generation_completed, the end state, then the context usage and
// context_overflow_detected. Lifecycle slice D3: Go broadcasts the
// completion and the usage around its end state, in that order.
func TestCtLifecycleFinishOverflow(t *testing.T) {
	r, llm, model, ws := lcdSetup(t, "ct-lcd-overflow")
	llm.On(tfStream(r.tag), mockllm.Reply{Text: "an overflowing reply", Usage: &mockllm.Usage{Input: 120000, Output: 7, CachedInput: 1000}})
	from := b25LogLen(t)
	// route: WS /ws/threads
	mark := generate(t, ws, r.tid, model, r.tag)
	r.finish(t, llm, mark, "overflow finish")
	if b24HasLog(t) {
		needle := "[turn-finish] thread " + r.tid + ": completion broadcast by Go"
		if lifecycleD3InGo() {
			eventually(t, 10*time.Second, "completion broadcast by Go", func() bool { return b27Count(t, from, needle) == 1 })
		} else if k := b27Count(t, from, needle); k != 0 {
			t.Errorf("thread %s: %d %q line(s) with the completion left to Node", r.tid, k, needle)
		}
	}
	b31NoWarn(t, from, r.tid)
	goldenCompare(t, "lifecycle-finish-overflow.golden.txt", r.lines)
	b28Clean(t)
}

// TestCtLifecycleFinishError (golden lifecycle-finish-error): a 400 before
// any output; finalizeTurnError ends the turn with generation_error.
func TestCtLifecycleFinishError(t *testing.T) {
	r, llm, model, ws := lcdSetup(t, "ct-lcd-error")
	llm.On(tfStream(r.tag), mockllm.Reply{Status: 400, ErrorMessage: "ct-lcd refused"})
	from := b25LogLen(t)
	// route: WS /ws/threads
	mark := generate(t, ws, r.tid, model, r.tag)
	r.finish(t, llm, mark, "error finish (400 before output)")
	// Lifecycle slice D4: the end state and generation_error are Go's.
	if b24HasLog(t) {
		needle := "[turn-finish] thread " + r.tid + ": generation_error broadcast by Go"
		if lifecycleD4InGo() {
			eventually(t, 10*time.Second, "generation_error broadcast by Go", func() bool { return b27Count(t, from, needle) == 1 })
		} else if k := b27Count(t, from, needle); k != 0 {
			t.Errorf("thread %s: %d %q line(s) with the error end left to Node", r.tid, k, needle)
		}
	}
	// Lifecycle endgame F3: Go deleted the generation at the error end.
	lifecycleF3Check(t, from, r.tid, lifecycleD4InGo())
	lifecycleF4Check(t, from, lifecycleD4InGo())
	b31NoWarn(t, from, r.tid)
	goldenCompare(t, "lifecycle-finish-error.golden.txt", r.lines)
	b28Clean(t)
}

// TestCtLifecycleFinishErrorAfterOutput (golden
// lifecycle-finish-error-output): text, then an in-stream error that is not
// retryable; finalizeTurn reports the captured error after the row.
func TestCtLifecycleFinishErrorAfterOutput(t *testing.T) {
	r, llm, model, ws := lcdSetup(t, "ct-lcd-errout")
	llm.On(tfStream(r.tag), mockllm.Reply{Text: "some words first", StreamError: "ct-lcd invalid tail", StreamErrorType: "invalid_request_error"})
	from := b25LogLen(t)
	// route: WS /ws/threads
	mark := generate(t, ws, r.tid, model, r.tag)
	r.finish(t, llm, mark, "error finish after output")
	b31NoWarn(t, from, r.tid)
	goldenCompare(t, "lifecycle-finish-error-output.golden.txt", r.lines)
	b28Clean(t)
}

// TestCtLifecycleRetrySuccess (golden lifecycle-retry-success): three 503s
// (the provider client's own two retries give up), the retry shell backs
// off once, and the next attempt answers.
func TestCtLifecycleRetrySuccess(t *testing.T) {
	r, llm, model, ws := lcdSetup(t, "ct-lcd-retryok")
	for i := 0; i < 3; i++ {
		llm.Once(tfStream(r.tag), mockllm.Reply{Status: 503, ErrorMessage: "ct-lcd overloaded"})
	}
	llm.On(tfStream(r.tag), mockllm.Reply{Text: "the retried reply", Usage: lcdUsage})
	from := b25LogLen(t)
	// route: WS /ws/threads
	mark := generate(t, ws, r.tid, model, r.tag)
	r.finish(t, llm, mark, "retry then success")
	if b24HasLog(t) {
		if k := b27Count(t, from, "[RETRY] Waiting "); k != 1 {
			t.Errorf("thread %s: %d retry backoffs, want 1", r.tid, k)
		}
	}
	// Lifecycle endgame F1: the send's generation, and the reset's when Go
	// runs the retry (Node's own retry shell mints its reset's in Node).
	creates := 1
	if lifecycleD1InGo() {
		creates = 2
	}
	lifecycleF1Check(t, from, r.tid, creates)
	// Lifecycle endgame F8: the reset and the attempt are pushes.
	lifecycleF8Check(t, from, r.tid, "reset", "attempt")
	b31NoWarn(t, from, r.tid)
	goldenCompare(t, "lifecycle-retry-success.golden.txt", r.lines)
	b28Clean(t)
}

// TestCtLifecycleRetryGiveUp (golden lifecycle-retry-giveup): every attempt
// streams nothing visible; the retry shell's empty-stream count (3) gives
// up with generation_error.
func TestCtLifecycleRetryGiveUp(t *testing.T) {
	r, llm, model, ws := lcdSetup(t, "ct-lcd-giveup")
	llm.On(tfStream(r.tag), mockllm.Reply{Text: ""})
	from := b25LogLen(t)
	// route: WS /ws/threads
	mark := generate(t, ws, r.tid, model, r.tag)
	r.finish(t, llm, mark, "retry then give up (empty stream)")
	// Lifecycle endgame F8: two attempts, then the give-up, as pushes.
	lifecycleF8Check(t, from, r.tid, "attempt", "attempt", "giveup")
	b31NoWarn(t, from, r.tid)
	goldenCompare(t, "lifecycle-retry-giveup.golden.txt", r.lines)
	b28Clean(t)
}

// TestCtLifecycleRetryBudget (golden lifecycle-retry-budget): every
// attempt answers 503 with Retry-After: 0 (the provider client's own
// retries go at once; the shell reads no Retry-After from the RetryError
// they end in); the retry shell's budget (6 in a row) backs off five times
// (1, 2, 4, 8, 16 s) and gives up with "Generation failed after 6
// retries" and the error's details.
func TestCtLifecycleRetryBudget(t *testing.T) {
	r, llm, model, ws := lcdSetup(t, "ct-lcd-budget")
	llm.On(tfStream(r.tag), mockllm.Reply{Status: 503, ErrorMessage: "ct-lcd budget overloaded", Header: http.Header{"Retry-After": {"0"}}})
	from := b25LogLen(t)
	// route: WS /ws/threads
	mark := generate(t, ws, r.tid, model, r.tag)
	r.finish(t, llm, mark, "retry budget spent (503 with Retry-After: 0)")
	if b24HasLog(t) {
		for _, w := range []struct {
			needle string
			n      int
		}{
			{"[RETRY] Waiting ", 5},
			{"[RETRY] Waiting 16000ms before retry...", 1},
			{"(Retry-After: ", 0},
			{"[RETRY] Retries exhausted (6 in a row, 6 this turn)", 1},
		} {
			if k := b27Count(t, from, w.needle); k != w.n {
				t.Errorf("thread %s: %d %q line(s), want %d", r.tid, k, w.needle, w.n)
			}
		}
	}
	b31NoWarn(t, from, r.tid)
	goldenCompare(t, "lifecycle-retry-budget.golden.txt", r.lines)
	b28Clean(t)
}

// TestCtLifecycleFinishAbort (golden lifecycle-finish-abort): a user stop
// while the reply streams; the stopped row and generation_stopped.
func TestCtLifecycleFinishAbort(t *testing.T) {
	r, llm, model, ws := lcdSetup(t, "ct-lcd-abort")
	llm.On(tfStream(r.tag), mockllm.Reply{Text: "streamed before the stop", Hold: true})
	from := b25LogLen(t)
	// route: WS /ws/threads
	mark := generate(t, ws, r.tid, model, r.tag)
	r.waitAssistant(mark, r.tid)
	r.waitAppend(mark, r.tid, "stop")
	tfSend(ws, "stop_generation", map[string]any{"threadId": r.tid})
	r.settleStopped(mark, r.tid)
	r.line("user stop mid-stream")
	r.project(mark)
	r.rows(r.tid)
	r.line("  provider requests " + itoa(r.requests(llm)))
	b31NoWarn(t, from, r.tid)
	goldenCompare(t, "lifecycle-finish-abort.golden.txt", r.lines)
	b28Clean(t)
}
