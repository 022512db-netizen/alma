//go:build contract

package contract

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// B27 (PLAN.md "B27 design"): with ALMA_GO_TURNS=1
//   - a steering row of a Go turn and a row the busy personal main thread
//     forks onto its path are inserted by Go's msgtree, which reads the parent
//     and depth from the activePath inside its transaction (parentFromPath);
//   - a retry / regenerate of a running Go turn is superseded by Go
//     (tool-context/close supersede) before the send reaches Node, and the
//     superseded turn's release waits for the new turn, so no bare
//     thread_generating:false falls between the two turns (rule 7);
//   - a client's connect-time generating_snapshot is built from Go's
//     registry and compared with Node's mirror byte for byte.
//
// The golden (gen-b27) is recorded in node mode and must be byte-identical in
// node, go, go-proxy and TURNS; the server log proves who did each step, and
// none of the B27 lines appear outside TURNS.

// b27Chain checks the active path is one chain: each row's parent is the
// row before it and its depth its index (the invariant a path-end write that
// raced a Go turn's own row would break).
func b27Chain(t *testing.T, c *ctClient, tid string) {
	t.Helper()
	ids, rows := tfRows(t, c, tid)
	for i, id := range ids {
		var want any
		if i > 0 {
			want = ids[i-1]
		}
		if p := dig(rows[id], "parentId"); p != want {
			t.Fatalf("thread %s: row %d (%s) parent %v, want %v; path %v", tid, i, id, p, want, ids)
		}
		if d, ok := dig(rows[id], "depth").(float64); ok && int(d) != i {
			t.Fatalf("thread %s: row %d (%s) depth %v; path %v", tid, i, id, d, ids)
		}
	}
}

// b27Count counts the log lines after from that contain all of needles.
func b27Count(t *testing.T, from int, needles ...string) int {
	l := b24Log(t)
	if from > len(l) {
		return 0
	}
	n := 0
	for _, line := range strings.Split(l[from:], "\n") {
		ok := true
		for _, s := range needles {
			if !strings.Contains(line, s) {
				ok = false
				break
			}
		}
		if ok {
			n++
		}
	}
	return n
}

// b27Lines waits, in TURNS mode, for at least n log lines after from with all
// of needles; in the other modes it checks there are none at all.
func b27Lines(t *testing.T, from, n int, needles ...string) {
	t.Helper()
	if !b24HasLog(t) {
		return
	}
	if !b24Turns() {
		if got := b27Count(t, 0, needles...); got > 0 {
			t.Errorf("mode %s: %d log line(s) with %q", ctServer(), got, needles)
		}
		return
	}
	eventually(t, 15*time.Second, strings.Join(needles, " … "), func() bool { return b27Count(t, from, needles...) >= n })
}

// b27NoBareFalse: between mark and the superseding turn's
// generation_completed, thread tid never read "not generating" (rule 7).
func b27NoBareFalse(t *testing.T, ws *ctWS, mark int, tid string) {
	t.Helper()
	for _, m := range ws.since(mark) {
		if m["type"] == "generation_completed" && dig(m, "data", "threadId") == tid {
			return
		}
		if threadEvent("thread_generating", tid)(m) && dig(m, "data", "isGenerating") == false {
			t.Fatalf("thread %s: a bare thread_generating false between the superseded turn and its replacement: %v", tid, m)
		}
	}
}

func TestCtGenB27(t *testing.T) {
	c := newClient(t)
	llm := ctLLM(t)
	_, model := ctProvider(t, c, llm, "custom")
	ws := wsDial(t, "/ws/threads")
	r := &b23Rec{t: t, c: c, ws: ws, n: newB22Norm()}
	var mainTid string
	newThread := func() string {
		tid := str(ctThread(t, c, map[string]any{"model": model})["id"])
		r.n.add(tid)
		return tid
	}

	// 1. Three messages during a live turn: three steering rows, in send
	// order, each on the end of the path (TURNS: inserted by Go, parent
	// from the path inside the transaction).
	{
		tid := newThread()
		llm.On(tfStream("ct-b27-steer"), mockllm.Reply{Text: "steered reply"})
		llm.On(tfStream("ct-b27-base"), mockllm.Reply{Text: "a slow answer that streams for a while", ChunkSize: 2, Delay: 60 * time.Millisecond})
		mark := generate(t, ws, tid, model, "ct-b27-base")
		r.waitAssistant(mark, tid)
		r.waitJSON(mark, tid, "text_append", "streamed text")
		from := b25LogLen(t)
		// route: WS /ws/threads
		for _, s := range []string{"one", "two", "three"} {
			generate(t, ws, tid, model, "ct-b27-steer "+s)
		}
		var steers []string
		for _, want := range []string{"ct-b27-steer one", "ct-b27-steer two", "ct-b27-steer three"} {
			m := ws.waitFor(mark, 10*time.Second, "steering row "+want, func(m map[string]any) bool {
				return m["type"] == "message_added" && dig(m, "data", "threadId") == tid && dig(m, "data", "metadata", "steering") == true &&
					strings.Contains(string(mustJSON(dig(m, "data", "message"))), want)
			})
			steers = append(steers, str(dig(m, "data", "id")))
		}
		turnEvents(t, ws, mark, tid)
		tfIdle(t, c, tid)
		time.Sleep(500 * time.Millisecond)
		ids, _ := tfRows(t, c, tid)
		for i := 1; i < len(steers); i++ {
			if a, b := indexOfStr(ids, steers[i-1]), indexOfStr(ids, steers[i]); a < 0 || b < 0 || a > b {
				t.Fatalf("steering rows %v out of send order in %v", steers, ids)
			}
		}
		b27Chain(t, c, tid)
		r.line("three steers during a live turn")
		r.project(mark, tid)
		r.rows(tid)
		r.b25Meta(tid)
		b26Claims(t, from, tid, "fold>served in Go", "fold>served in Go", "fold>served in Go")
		b27Lines(t, from, 3, "[msgtree] thread "+tid+": user row ", "(parent from path)")
		b27Lines(t, from, 3, "[Steering] queued user message for in-flight generation on thread "+tid, "row written by Go")
	}

	// 2. A retry and 3. a regenerate of a running turn: superseded (TURNS:
	// by Go, before the send reaches Node), no bare false in between.
	for _, kind := range []string{"retry", "regenerate"} {
		tid := newThread()
		llm.Once(tfStream("ct-b27-"+kind+"-held"), mockllm.Reply{Text: "held reply", Hold: true})
		llm.On(tfStream("ct-b27-"+kind+"-held"), mockllm.Reply{Text: kind + " reply"})
		mark := generate(t, ws, tid, model, "ct-b27-"+kind+"-held")
		a := r.waitAssistant(mark, tid)
		r.waitAppend(mark, tid, "reply")
		goTurn := ""
		if b24HasLog(t) && b24Turns() {
			goTurn = b24GoTurn(t, tid)
		}
		from := b25LogLen(t)
		data := map[string]any{"threadId": tid, "model": model, "enabledMCPServerIds": []any{}}
		if kind == "retry" {
			data["retryOfMessageId"] = a
		} else {
			data["regenerate"] = true
		}
		emark := tfSend(ws, "generate_response", data)
		ws.waitFor(emark, 60*time.Second, "superseding turn completed", func(m map[string]any) bool {
			return m["type"] == "generation_completed" && dig(m, "data", "threadId") == tid
		})
		b27NoBareFalse(t, ws, emark, tid)
		tfIdle(t, c, tid)
		time.Sleep(700 * time.Millisecond)
		b27Chain(t, c, tid)
		r.line(kind + " during a live turn")
		b27ProjectNoStopped(r, emark, tid)
		r.rows(tid)
		r.b25Meta(tid)
		b26Claims(t, from, tid, "supersede>supersede")
		b27Lines(t, from, 1, "[genctl] thread "+tid+": supersede of go turn "+goTurn, "executed by Go")
		lifecycleF2Check(t, from, tid, "supersede", goTurn)
		b27Lines(t, from, 1, "[Generation] edit/retry arrived while thread "+tid+" is generating; superseded turn", "already stopped by Go")
		b27Lines(t, from, 1, "[GoTurn] thread "+tid+": superseded turn ", " released (")
		if b24HasLog(t) && b24Turns() {
			b24TurnEnded(t, goTurn)
		}
	}

	// 4. A message to the busy personal main thread: its row forked onto
	// the path's end (TURNS: by Go), the turn untouched.
	{
		tid := b26Main(t, c, model)
		mainTid = tid
		r.n.add(tid)
		llm.On(tfStream("ct-b27-main-held"), mockllm.Reply{Text: "held reply", Hold: true})
		llm.On(func(q *mockllm.Request) bool { return bytes.Contains(q.Body, []byte("ct-b27-fork")) }, mockllm.Reply{Text: "CHAT side answer"})
		mark := generate(t, ws, tid, model, "ct-b27-main-held")
		r.waitAssistant(mark, tid)
		r.waitAppend(mark, tid, "reply")

		// 5. A client connecting now gets the thread in its snapshot (TURNS:
		// from Go's registry, agreeing with Node's mirror).
		from := b25LogLen(t)
		snap := b24Snapshot(t)
		r.line("snapshot while the main thread generates: listed=" + b23v(snap[tid]))
		b27Lines(t, from, 1, "generating_snapshot served from Go's registry", "agrees with Node's mirror")

		from = b25LogLen(t)
		generate(t, ws, tid, model, "ct-b27-fork question")
		fork := ws.waitFor(mark, 10*time.Second, "fork row", func(m map[string]any) bool {
			return m["type"] == "message_added" && dig(m, "data", "threadId") == tid && dig(m, "data", "message", "role") == "user" &&
				dig(m, "data", "metadata", "personalBusy") == true
		})
		ws.waitFor(mark, 30*time.Second, "side answer", func(m map[string]any) bool {
			return m["type"] == "message_added" && dig(m, "data", "threadId") == tid && dig(m, "data", "message", "role") == "assistant" &&
				strings.Contains(string(mustJSON(dig(m, "data", "message"))), "side answer")
		})
		if !b24Generating(t, c, tid) {
			t.Fatal("the fork stopped the main thread's turn")
		}
		forkID := str(dig(fork, "data", "id"))
		b27Lines(t, from, 1, "[Personal] thread "+tid+": row "+forkID+" appended to the main path by Go")
		b27Lines(t, from, 2, "[msgtree] thread "+tid+": ", "(parent from path)")
		smark := tfSend(ws, "stop_generation", map[string]any{"threadId": tid})
		r.settleStopped(smark, tid)
		b27Chain(t, c, tid)
		r.line("send to the busy personal main thread")
		r.line("  fork row " + r.rowLabel(forkID) + " parent=" + r.rowLabel(str(dig(fork, "data", "parentId"))) +
			" steering=" + b23v(dig(fork, "data", "metadata", "steering")) + " personalBusy=" + b23v(dig(fork, "data", "metadata", "personalBusy")))
		r.rows(tid)
		r.b25Meta(tid)
		b26Claims(t, from, tid, "fold>fork")
	}

	// 6. After it all, an idle snapshot.
	{
		from := b25LogLen(t)
		snap := b24Snapshot(t)
		r.line("idle snapshot: main thread listed=" + b23v(snap[mainTid]))
		b27Lines(t, from, 1, "generating_snapshot served from Go's registry", "agrees with Node's mirror")
	}
	if b24HasLog(t) {
		if n := b27Count(t, 0, "generating_snapshot disagrees with Node's mirror"); n > 0 {
			t.Errorf("%d generating_snapshot disagreement(s) with Node's mirror", n)
		}
	}

	goldenCompare(t, "gen-b27.golden.txt", r.lines)
}

// b27ProjectNoStopped is project without the stopped writes: the superseded
// turn's repeated stopped write lands before or after the new turn's second
// thread_generating true depending on timing, in every mode.
func b27ProjectNoStopped(r *b23Rec, mark int, tid string) {
	var prev string
	for _, m := range r.ws.since(mark) {
		if dig(m, "data", "id") != tid && dig(m, "data", "threadId") != tid {
			continue
		}
		s := r.proj(m)
		if s == "" || strings.HasPrefix(s, "message_updated ") || s == prev {
			continue
		}
		prev = s
		r.line("  ws " + s)
	}
}
