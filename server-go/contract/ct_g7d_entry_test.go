//go:build contract

package contract

import (
	"os"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// G7 4.3: the finalize route's Go state, and the entry claim (step 2: Go's
// entry writes a claimed send's user row before the frame reaches Node).

// TestCtLifecycleFinalizeFromNode (golden lifecycle-finalize-node): a turn
// whose finalize ingredients come from Node (/turn/finalize). No contract
// turn changes its selections or leaves a tool part unfinished, so the
// turn carries "ct-stale-selections" (turns.ctStaleSelections). With Go's
// finalize on, Node's adoptFinishState checks Go's state and agrees.
func TestCtLifecycleFinalizeFromNode(t *testing.T) {
	c, llm, model, ws, r := b28Setup(t)
	tid := str(ctThread(t, c, map[string]any{"model": model})["id"])
	r.n.add(tid)
	llm.On(tfStream("ct-g7d-finz"), mockllm.Reply{Text: "finalize reply"})
	from := b25LogLen(t)
	// route: WS /ws/threads
	mark := generate(t, ws, tid, model, "ct-g7d-finz ct-stale-selections")
	ws.waitFor(mark, 30*time.Second, "turn completed", func(m map[string]any) bool {
		return m["type"] == "generation_completed" && dig(m, "data", "threadId") == tid
	})
	tfIdle(t, c, tid)
	time.Sleep(700 * time.Millisecond)
	r.line("a turn whose finalize ingredients come from Node")
	r.project(mark, tid)
	r.rows(tid)
	if b24HasLog(t) {
		fromNode := b27Count(t, from, ": finalize ingredients from Node ")
		agrees := b27Count(t, from, "[GoPrepare] thread "+tid+": finalize state agrees with Go")
		mismatch := b27Count(t, from, "[GoPrepare] mismatch")
		if lifecycleCInGo() && g7PrepareInGo() && os.Getenv("ALMA_NODE_GEN_FINISH_STATE") != "1" {
			if fromNode != 1 || agrees != 1 {
				t.Errorf("thread %s: ingredient calls %d, finalize agrees %d, want 1 and 1", tid, fromNode, agrees)
			}
			eventually(t, 15*time.Second, "finalize written in Go", func() bool {
				return b27Count(t, from, "[turn-finish] thread "+tid+": finalize of ") == 1
			})
		} else if lifecycleCInGo() {
			if fromNode != 1 {
				t.Errorf("thread %s: ingredient calls %d, want 1", tid, fromNode)
			}
		} else if fromNode != 0 || agrees != 0 {
			t.Errorf("mode %s: ingredient calls %d, finalize agrees %d", ctServer(), fromNode, agrees)
		}
		if mismatch != 0 {
			t.Errorf("%d GoPrepare mismatch line(s)", mismatch)
		}
	}
	b31NoWarn(t, from, tid)
	goldenCompare(t, "lifecycle-finalize-node.golden.txt", r.lines)
	b28Clean(t)
}

// entryClaimOn: the claim decides (on by default, threads.EntryClaimEnabled),
// and Go's entry writes the user rows.
func entryClaimOn() bool {
	for _, k := range []string{"ALMA_NODE_GEN_TURN_ENTRY", "ALMA_NODE_GEN_OWNER", "ALMA_NODE_GEN_REGISTRY", "ALMA_NODE_GEN_TURN_ENTRY_ROW"} {
		if os.Getenv(k) == "1" {
			return false
		}
	}
	return b24Turns() && os.Getenv("ALMA_GO_TURN_ENTRY_CLAIM") != "0"
}

// TestCtEntryClaimSends (golden entry-claim-sends): a new chat on thread A
// held mid-stream; a new chat on thread B while A streams (the user switched
// threads); A stopped; B's answer retried. Claim mode: A's and B's user rows
// are written by Go's entry, the retry stays in Node ("retry fold"); every
// mode records the same frames and rows.
func TestCtEntryClaimSends(t *testing.T) {
	c, llm, model, ws, r := b28Setup(t)
	ta := str(ctThread(t, c, map[string]any{"model": model})["id"])
	tb := str(ctThread(t, c, map[string]any{"model": model})["id"])
	r.n.add(ta)
	r.n.add(tb)
	from := b25LogLen(t)
	// route: WS /ws/threads
	ma := b24Held(t, r, llm, model, ta, "ct-g7d-entry-a")
	llm.Once(tfStream("ct-g7d-entry-b"), mockllm.Reply{Text: "b answer"})
	llm.On(tfStream("ct-g7d-entry-b"), mockllm.Reply{Text: "b retried"})
	mb := generate(t, ws, tb, model, "ct-g7d-entry-b")
	ws.waitFor(mb, 30*time.Second, "b completed", func(m map[string]any) bool {
		return m["type"] == "generation_completed" && dig(m, "data", "threadId") == tb
	})
	tfIdle(t, c, tb)
	smark := tfSend(ws, "stop_generation", map[string]any{"threadId": ta})
	r.settleStopped(smark, ta)
	ids, _ := tfRows(t, c, tb)
	if len(ids) != 2 {
		t.Fatalf("thread b rows %v", ids)
	}
	rm := tfSend(ws, "generate_response", map[string]any{"threadId": tb, "model": model, "retryOfMessageId": ids[1], "enabledMCPServerIds": []any{}})
	ws.waitFor(rm, 30*time.Second, "retry completed", func(m map[string]any) bool {
		return m["type"] == "generation_completed" && dig(m, "data", "threadId") == tb
	})
	tfIdle(t, c, tb)
	time.Sleep(700 * time.Millisecond)
	r.line("a held, b sent and answered, a stopped")
	r.project(ma, ta)
	r.rows(ta)
	r.line("b, then b retried")
	r.project(mb, tb)
	r.rows(tb)
	// The projection folds repeated frames: one message_added per user row
	// (Go's entry pushed it; Node must not push it again).
	for _, th := range []struct {
		tid  string
		mark int
	}{{ta, ma}, {tb, mb}} {
		n := 0
		for _, m := range ws.since(th.mark) {
			if m["type"] == "message_added" && dig(m, "data", "threadId") == th.tid && dig(m, "data", "message", "role") == "user" {
				n++
			}
		}
		if n != 1 {
			t.Errorf("thread %s: %d user message_added frames, want 1", th.tid, n)
		}
	}
	if b24HasLog(t) {
		entered := b27Count(t, from, ": entry is Go's (user row ")
		retry := b27Count(t, from, "on thread "+tb+": entry stays in Node (retry fold)")
		lost := b27Count(t, from, "the send took no turn") + b27Count(t, from, "did not reach Node")
		switch {
		case entryClaimOn():
			if entered != 2 || retry != 1 {
				t.Errorf("entries in Go %d, retry fallbacks %d, want 2 and 1", entered, retry)
			}
		case entered != 0:
			t.Errorf("mode %s (claim off): %d entries in Go", ctServer(), entered)
		}
		if lost != 0 {
			t.Errorf("%d entered row(s) no turn took", lost)
		}
		b31NoWarn(t, from, ta)
		b31NoWarn(t, from, tb)
	}
	goldenCompare(t, "entry-claim-sends.golden.txt", r.lines)
	b28Clean(t)
}
