//go:build contract

package contract

import (
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// B29 (PLAN.md "B29 design"). With ALMA_GO_TURNS=1:
//   - Node's generation reads take Go's answer once Go has acked every gen
//     frame for the thread (claim_end and steer frames no longer make a read
//     lag); "[GenMirror] … lagging" is the only case where Node's own value
//     is used.
//   - turn_run carries the generation id of Node's set; Go owns the turn
//     only when its registry holds that id ("streams on gid G (set acked
//     before turn_run)"), otherwise "[genreg] WARN".
//   - Go serves notify, batch-delete and PUT goal: its registry decides busy
//     ("[gen-b29] …"), Node writes in one synchronous step and re-checks
//     ("[GoBusy] …"). Since B30 Go writes the idle notice row itself
//     ("[gen-b30] … Go wrote row", "[GoNotice] …").
// In the other modes none of these lines exist and the responses are the
// same (golden gen-b29, recorded in node mode).

// b29Lagging counts Node's lagging reads for thread tid after from.
func b29Lagging(t *testing.T, from int, tid string) int {
	t.Helper()
	if !b24HasLog(t) {
		return 0
	}
	return b27Count(t, from, "[GenMirror] ", " thread "+tid+": lagging")
}

// TestCtGenB29NoLag: a turn, then a second send the moment the first ends
// (the reads around a turn end and the next prepare are the ones that used
// to lag behind a claim_end frame). No read for the thread lags, and both
// turns stream on a generation id Go had acked.
func TestCtGenB29NoLag(t *testing.T) {
	c, llm, model, ws, _ := b28Setup(t)
	llm.On(tfStream("ct-b29-nolag-1"), mockllm.Reply{Text: "first reply"})
	llm.On(tfStream("ct-b29-nolag-2"), mockllm.Reply{Text: "second reply"})
	tid := str(ctThread(t, c, map[string]any{"model": model})["id"])
	from := b25LogLen(t)
	// route: WS /ws/threads
	mark := generate(t, ws, tid, model, "ct-b29-nolag-1")
	turnEvents(t, ws, mark, tid)
	mark = generate(t, ws, tid, model, "ct-b29-nolag-2")
	turnEvents(t, ws, mark, tid)
	tfIdle(t, c, tid)
	if b24Turns() {
		b27Lines(t, from, 2, "[genreg] thread "+tid+": turn ", "streams on gid", "(set acked before turn_run)")
	} else {
		b27Lines(t, from, 1, "streams on gid")
	}
	if n := b29Lagging(t, from, tid); n > 0 {
		t.Errorf("thread %s: %d lagging mirror read(s)", tid, n)
	}
	if b24HasLog(t) {
		if n := b27Count(t, from, "[genreg] WARN thread "+tid); n > 0 {
			t.Errorf("thread %s: %d genreg WARN line(s)", tid, n)
		}
	}
	b28Clean(t)
}

func b29Goal(r *b23Rec, what string, o map[string]any) {
	g, _ := o["goal"].(map[string]any)
	r.line(what + ": started=" + b23v(o["started"]) + " condition=" + b23v(g["condition"]) +
		" paused=" + b23v(g["pausedAt"] != nil) + " turnsEvaluated=" + b23v(g["turnsEvaluated"]))
}

func b29Status(r *b23Rec, what string, resp *ctResp) {
	r.line(what + ": " + b23v(resp.Status) + " " + strings.TrimSpace(string(resp.Body)))
}

// TestCtGenB29Busy: the three routes while a turn holds the thread and once
// it is idle. Goldened (node mode) and, in TURNS mode, the log proves Go
// decided busy and Node wrote.
func TestCtGenB29Busy(t *testing.T) {
	c, llm, model, ws, r := b28Setup(t)
	held := str(ctThread(t, c, map[string]any{"model": model})["id"])
	idle := str(ctThread(t, c, map[string]any{"model": model})["id"])
	r.n.add(held)
	// route: WS /ws/threads
	b24Held(t, r, llm, model, held, "ct-b29-busy")
	from := b25LogLen(t)

	// Notify: 409 while generating; the validation answers stay Node's.
	// route: POST /api/threads/:threadId/notify
	b29Status(r, "notify while generating", c.post("/api/threads/"+esc(held)+"/notify", map[string]any{"text": "ct-b29 notice busy"}).Want(409))
	b29Status(r, "notify blank", c.post("/api/threads/"+esc(held)+"/notify", map[string]any{"text": "   "}).Want(400))
	b29Status(r, "notify missing thread", c.post("/api/threads/ct-b29-missing/notify", map[string]any{"text": "x"}).Want(404))
	b27Lines(t, from, 1, "[gen-b29] notify thread "+held+": busy in Go (409)")

	// Goal while generating: set, no opening turn; pause and edit keep it.
	// route: PUT /api/threads/:id/goal
	b29Goal(r, "goal while generating", c.put("/api/threads/"+esc(held)+"/goal", map[string]any{"condition": "ct-b29 goal held"}).Want(200).Obj())
	b29Goal(r, "goal paused", c.put("/api/threads/"+esc(held)+"/goal", map[string]any{"condition": "x", "paused": true}).Want(200).Obj())
	b29Goal(r, "goal edited", c.put("/api/threads/"+esc(held)+"/goal", map[string]any{"condition": "ct-b29 goal edited", "edit": true}).Want(200).Obj())
	b29Status(r, "goal blank", c.put("/api/threads/"+esc(held)+"/goal", map[string]any{"condition": "  "}).Want(400))
	b27Lines(t, from, 3, "[gen-b29] goal thread "+held+": busy in Go")
	b27Lines(t, from, 1, "[GoBusy] goal start thread "+held+": busy in Go")

	// Batch delete: the held thread is skipped, the idle one deleted.
	// route: POST /api/threads/batch-delete
	bd := c.post("/api/threads/batch-delete", map[string]any{"threadIds": []any{held, idle}}).Want(200).Obj()
	label := func(v any) string {
		var out []string
		list, _ := v.([]any)
		for _, x := range list {
			switch str(x) {
			case held:
				out = append(out, "held")
			case idle:
				out = append(out, "idle")
			default:
				out = append(out, "other")
			}
		}
		return b23v(out)
	}
	r.line("batch delete: deletedCount=" + b23v(bd["deletedCount"]) + " deleted=" + label(bd["deleted"]) + " skipped=" + label(bd["skipped"]))
	b29Status(r, "batch delete empty", c.post("/api/threads/batch-delete", map[string]any{}).Want(400))
	r.line("idle thread after batch delete: " + b23v(c.get("/api/threads/"+esc(idle)).Status))
	// B31: Go deletes the batch itself (TestCtGenB31BatchDelete).
	b27Lines(t, from, 1, "[gen-b31] batch delete thread "+held+": busy in Go (skipped)")
	b27Lines(t, from, 1, "[gen-b31] batch delete thread "+idle+": Go deleted")
	b27Lines(t, from, 1, "[GoDeleted] thread "+idle+": Node's cleanup ran")

	// Stop (the goal is paused: no evaluation after the turn).
	smark := tfSend(ws, "stop_generation", map[string]any{"threadId": held})
	r.settleStopped(smark, held)
	tfIdle(t, c, held)

	// Notify while idle: Node writes the row at the end of the path.
	from = b25LogLen(t)
	nb := c.post("/api/threads/"+esc(held)+"/notify", map[string]any{"text": "ct-b29 notice idle"}).Want(200).Obj()
	r.line("notify while idle: ok=" + b23v(nb["ok"]) + " messageId=" + b23v(str(nb["messageId"]) != ""))
	ids, rows := tfRows(t, c, held)
	if len(ids) == 0 || ids[len(ids)-1] != str(nb["messageId"]) {
		t.Fatalf("the notice row is not the end of the path: %v", ids)
	}
	last := rows[ids[len(ids)-1]]
	r.line("  last row: role=" + b23v(dig(last, "message", "role")) + " text=" + b23v(dig(last, "message", "parts", 0, "text")))
	// B30: Go writes the idle notice itself, Node indexes and broadcasts it.
	b27Lines(t, from, 1, "[gen-b30] notify thread "+held+": Go wrote row "+str(nb["messageId"]))
	b27Lines(t, from, 1, "[GoNotice] thread "+held+": row "+str(nb["messageId"])+" indexed and broadcast")
	if b24HasLog(t) {
		if k := b27Count(t, from, "[GoBusy] notify thread "+held); k > 0 {
			t.Errorf("thread %s: Node wrote the idle notice (%d [GoBusy] notify line(s))", held, k)
		}
	}

	// route: DELETE /api/threads/:id/goal
	r.line("goal cleared: " + b23v(c.del("/api/threads/"+esc(held)+"/goal").Want(200).Obj()["cleared"]))
	b28Clean(t)
	goldenCompare(t, "gen-b29.golden.txt", r.lines)
}

// TestCtGenB29GoalStart: PUT goal on an idle thread starts the opening turn
// (Go: idle; Node: idle at the write too). The goal is cleared while the
// turn holds, so no evaluation follows it.
func TestCtGenB29GoalStart(t *testing.T) {
	c, llm, model, ws, r := b28Setup(t)
	tid := str(ctThread(t, c, map[string]any{"model": model})["id"])
	llm.On(tfStream("ct-b29-goal-start"), mockllm.Reply{Text: "goal reply", Hold: true})
	from := b25LogLen(t)
	mark := ws.mark()
	// route: PUT /api/threads/:id/goal
	o := c.put("/api/threads/"+esc(tid)+"/goal", map[string]any{"condition": "ct-b29-goal-start"}).Want(200).Obj()
	if o["started"] != true {
		t.Fatalf("goal on an idle thread did not start a turn: %v", o)
	}
	r.waitAssistant(mark, tid)
	r.waitAppend(mark, tid, "reply")
	c.del("/api/threads/" + esc(tid) + "/goal").Want(200)
	smark := tfSend(ws, "stop_generation", map[string]any{"threadId": tid})
	r.settleStopped(smark, tid)
	tfIdle(t, c, tid)
	b27Lines(t, from, 1, "[gen-b31] goal thread "+tid+": Go wrote goal (create)") // B31: Go writes it
	b29GoalStartLines(t, from, tid)
	b28Clean(t)
}

// b29GoalStartLines: who started thread tid's opening goal turn. Go sends
// it (go-bridge(goal-start)) unless ALMA_NODE_GOAL_START=1 keeps Node's
// startGoalTurn, which asks Go's busy state first.
func b29GoalStartLines(t *testing.T, from int, tid string) {
	t.Helper()
	if !goalStartGo() {
		b27Lines(t, from, 1, "[GoGoal] thread "+tid+": goal_updated broadcast, opening turn started")
		b27Lines(t, from, 1, "[GoBusy] goal start thread "+tid+": idle in Go")
		return
	}
	b27Lines(t, from, 1, "[GoGoal] thread "+tid+": goal_updated broadcast, opening turn from Go")
	b27Lines(t, from, 1, "[Goal] thread "+tid+": opening turn started from Go (claim ")
	if k := b27Count(t, from, "[GoBusy] goal start thread "+tid); k > 0 {
		t.Errorf("thread %s: Node started the opening goal turn too (%d [GoBusy] goal start line(s))", tid, k)
	}
}

// TestCtGenB29ClaimNotify (TURNS): a notice sent while Go's claim holds a
// send (its user row held after Go's commit, the turn not registered in
// Node yet) is Go's 409: Go's Busy counts the claim.
func TestCtGenB29ClaimNotify(t *testing.T) {
	if !b24Turns() {
		t.Skip("the claim window exists only with ALMA_GO_TURNS=1")
	}
	c, llm, model, ws, _ := b28Setup(t)
	llm.On(tfStream("ct-b29-claim"), mockllm.Reply{Text: "claim reply"})
	tid := str(ctThread(t, c, map[string]any{"model": model})["id"])
	from := b25LogLen(t)
	// route: WS /ws/threads
	mark := generate(t, ws, tid, model, "ct-b29-claim ct-hold-user-row")
	eventually(t, 15*time.Second, "held user row", func() bool {
		return b27Count(t, from, "[msgtree] thread "+tid+": test hold ") > 0
	})
	// route: POST /api/threads/:threadId/notify
	resp := c.post("/api/threads/"+esc(tid)+"/notify", map[string]any{"text": "ct-b29 notice in the claim"}).Want(409)
	if !strings.Contains(string(resp.Body), "Thread is generating") {
		t.Fatalf("notice in the claim window: %s", resp.Body)
	}
	b27Lines(t, from, 1, "[gen-b29] notify thread "+tid+": busy in Go (409)")
	turnEvents(t, ws, mark, tid)
	tfIdle(t, c, tid)
	b28Clean(t)
}
