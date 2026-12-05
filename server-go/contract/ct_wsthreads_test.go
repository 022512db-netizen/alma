//go:build contract

package contract

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/yetone/alma/server-go/internal/mockllm"
)

// Chat flows over /ws/threads: retry, edit, regenerate, stop, supersede,
// steering, version switching, reconnect snapshots and fan-out. These are
// the transitions the renderer's thread-state ledger reconciles
// (shared/lib/threadStateLedger.ts), so the order and payload of each event
// matter.

// tfStream matches the streamed generation request whose last user text
// contains substr (title generation and other side calls do not stream).
func tfStream(substr string) func(*mockllm.Request) bool {
	return func(r *mockllm.Request) bool {
		return r.IsGeneration() && r.Stream && strings.Contains(r.LastUserText(), substr)
	}
}

// tfSend sends a raw /ws/threads client message and returns the mark taken
// before sending.
func tfSend(ws *ctWS, typ string, data map[string]any) int {
	mark := ws.mark()
	ws.send(map[string]any{"type": typ, "data": data})
	return mark
}

func tfUser(text string) map[string]any {
	return map[string]any{"role": "user", "parts": []any{map[string]any{"type": "text", "text": text}}}
}

// tfAdded returns the ids of the message_added rows with role in evs.
func tfAdded(evs []map[string]any, role string) []string {
	var out []string
	for _, m := range evs {
		if m["type"] == "message_added" && dig(m, "data", "message", "role") == role {
			out = append(out, str(dig(m, "data", "id")))
		}
	}
	return out
}

// tfTurn runs one plain turn and returns the user and assistant row ids.
func tfTurn(t *testing.T, ws *ctWS, tid, model, text string) (string, string, []map[string]any) {
	t.Helper()
	evs := turnEvents(t, ws, generate(t, ws, tid, model, text), tid)
	u, a := tfAdded(evs, "user"), tfAdded(evs, "assistant")
	if len(u) != 1 || len(a) != 1 || indexOf(evs, 0, isType("generation_completed")) < 0 {
		t.Fatalf("turn %q: users %v assistants %v; types %v", text, u, a, evTypes(evs))
	}
	return u[0], a[0], evs
}

// tfRows returns the rows on the thread's active path (GET /api/threads/:id
// hydrates only those) keyed by id, plus the ids in order.
func tfRows(t *testing.T, c *ctClient, tid string) ([]string, map[string]map[string]any) {
	t.Helper()
	msgs, _ := c.get("/api/threads/" + esc(tid)).Want(200).Obj()["messages"].([]any)
	var ids []string
	rows := map[string]map[string]any{}
	for _, m := range msgs {
		r := m.(map[string]any)
		ids = append(ids, str(r["id"]))
		rows[str(r["id"])] = r
	}
	return ids, rows
}

// tfAll returns the ids of every stored row, in the order
// GET /api/threads/:threadId/messages lists them (all versions, not only
// the active path).
func tfAll(t *testing.T, c *ctClient, tid string) []string {
	t.Helper()
	var ids []string
	for _, m := range c.get("/api/threads/" + esc(tid) + "/messages").Want(200).Arr() {
		ids = append(ids, str(dig(m, "id")))
	}
	return ids
}

// tfSendRaw writes a raw text frame.
func tfSendRaw(t *testing.T, ws *ctWS, frame string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := ws.conn.Write(ctx, websocket.MessageText, []byte(frame)); err != nil {
		t.Fatal(err)
	}
}

func tfEq(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// tfIdle waits until the thread is no longer generating on the server.
func tfIdle(t *testing.T, c *ctClient, tid string) {
	t.Helper()
	eventually(t, 15*time.Second, "thread idle", func() bool {
		return c.get("/api/threads/"+esc(tid)).Want(200).Obj()["isGenerating"] == false
	})
}

func TestThreadFlowRetryAndSwitchVersion(t *testing.T) {
	c := newClient(t)
	llm := ctLLM(t)
	_, model := ctProvider(t, c, llm, "custom")
	tid := str(ctThread(t, c, map[string]any{"model": model})["id"])
	ws := wsDial(t, "/ws/threads")
	llm.Once(tfStream("ct-retry-turn"), mockllm.Reply{Text: "first answer"})
	llm.On(tfStream("ct-retry-turn"), mockllm.Reply{Text: "second answer"})

	// route: WS /ws/threads
	u, a1, _ := tfTurn(t, ws, tid, model, "ct-retry-turn")

	// Retry: no user message, retryOfMessageId names the assistant row. The
	// new assistant row takes the old one's slot under the same parent.
	mark := tfSend(ws, "generate_response", map[string]any{"threadId": tid, "model": model, "retryOfMessageId": a1, "enabledMCPServerIds": []any{}})
	evs := turnEvents(t, ws, mark, tid)
	if us := tfAdded(evs, "user"); len(us) != 0 {
		t.Fatalf("retry added user rows %v", us)
	}
	as := tfAdded(evs, "assistant")
	if len(as) != 1 || as[0] == a1 {
		t.Fatalf("retry assistant rows %v; types %v", as, evTypes(evs))
	}
	a2 := as[0]
	added := evs[indexOf(evs, 0, func(m map[string]any) bool { return m["type"] == "message_added" && dig(m, "data", "id") == a2 })]
	assertShape(t, "retry message_added", added, obj{"data": obj{"id": a2, "threadId": tid, "parentId": u, "depth": 1.0}})
	on := indexOf(evs, 0, func(m map[string]any) bool { return m["type"] == "thread_generating" && dig(m, "data", "isGenerating") == true })
	if on < 0 || indexOf(evs, on, func(m map[string]any) bool { return m["type"] == "message_added" && dig(m, "data", "id") == a2 }) < 0 {
		t.Fatalf("retry event order; types %v", evTypes(evs))
	}
	done := evs[indexOf(evs, 0, isType("generation_completed"))]
	if dig(done, "data", "assistantMessageId") != a2 {
		t.Fatalf("retry completed for %v, want %s", dig(done, "data", "assistantMessageId"), a2)
	}
	// The retried request carries the history up to the user message only.
	if r := llm.RequestsOf(mockllm.KindChat); len(r) == 0 || strings.Contains(string(r[len(r)-1].Body), "first answer") {
		t.Fatalf("retry request still carries the replaced answer")
	}

	// The active path now ends at the new version; the old one is kept off-path.
	ids, rows := tfRows(t, c, tid)
	if !tfEq(ids, []string{u, a2}) || assistantText(rows[a2]) != "second answer" {
		t.Fatalf("after retry: %v", ids)
	}
	if ap := t2ActivePath(t, c, tid); !tfEq(ap, []string{u, a2}) {
		t.Fatalf("activePath after retry %v", ap)
	}
	// route: GET /api/threads/:threadId/messages
	// The messages list keeps every version, in creation order.
	if all := tfAll(t, c, tid); !tfEq(all, []string{u, a1, a2}) {
		t.Fatalf("all rows after retry: %v", all)
	}

	// route: POST /api/messages/:messageId/switch-version
	c.post("/api/messages/ct-no-such-message/switch-version", map[string]any{"direction": "prev"}).Want(404)
	mark = ws.mark()
	v := c.post("/api/messages/"+esc(a2)+"/switch-version", map[string]any{"direction": "prev"}).Want(200).Obj()
	assertShape(t, "switch prev", v, obj{"activePath": arr{"string"}})
	if ap := t2Strs(v["activePath"].([]any)); !tfEq(ap, []string{u, a1}) {
		t.Fatalf("prev activePath %v, want [%s %s]", ap, u, a1)
	}
	ws.waitFor(mark, 5*time.Second, "thread_updated after switch", func(m map[string]any) bool {
		if !threadEvent("thread_updated", tid)(m) {
			return false
		}
		ap, _ := dig(m, "data", "metadata", "activePath").([]any)
		return tfEq(t2Strs(ap), []string{u, a1})
	})
	ids, rows = tfRows(t, c, tid)
	if !tfEq(ids, []string{u, a1}) || assistantText(rows[a1]) != "first answer" {
		t.Fatalf("after switch prev: %v", ids)
	}
	// Siblings cycle: next from the last version wraps to the first.
	v = c.post("/api/messages/"+esc(a1)+"/switch-version", map[string]any{"direction": "next"}).Want(200).Obj()
	if ap := t2Strs(v["activePath"].([]any)); !tfEq(ap, []string{u, a2}) {
		t.Fatalf("next activePath %v", ap)
	}
	v = c.post("/api/messages/"+esc(a2)+"/switch-version", map[string]any{"direction": "next"}).Want(200).Obj()
	if ap := t2Strs(v["activePath"].([]any)); !tfEq(ap, []string{u, a1}) {
		t.Fatalf("next wraps: %v", ap)
	}
	// toMessageId selects one directly.
	v = c.post("/api/messages/"+esc(a1)+"/switch-version", map[string]any{"toMessageId": a2}).Want(200).Obj()
	if ap := t2Strs(v["activePath"].([]any)); !tfEq(ap, []string{u, a2}) {
		t.Fatalf("toMessageId activePath %v", ap)
	}
	// A message that is off the active path leaves the path unchanged.
	v = c.post("/api/messages/"+esc(a1)+"/switch-version", map[string]any{"toMessageId": a1}).Want(200).Obj()
	if ap := t2Strs(v["activePath"].([]any)); !tfEq(ap, []string{u, a2}) {
		t.Fatalf("off-path switch changed activePath to %v", ap)
	}
}

func TestThreadFlowRegenerate(t *testing.T) {
	c := newClient(t)
	llm := ctLLM(t)
	_, model := ctProvider(t, c, llm, "custom")
	tid := str(ctThread(t, c, map[string]any{"model": model})["id"])
	ws := wsDial(t, "/ws/threads")
	llm.Once(tfStream("ct-regen-turn"), mockllm.Reply{Status: 400, ErrorMessage: "ct upstream refused"})
	llm.Once(tfStream("ct-regen-turn"), mockllm.Reply{Text: "regen one"})
	llm.On(tfStream("ct-regen-turn"), mockllm.Reply{Text: "regen two"})

	// route: WS /ws/threads
	// A turn that fails upstream leaves the user message as the path's tail.
	evs := turnEvents(t, ws, generate(t, ws, tid, model, "ct-regen-turn"), tid)
	if indexOf(evs, 0, isType("generation_error")) < 0 {
		t.Fatalf("no generation_error; types %v", evTypes(evs))
	}
	u := tfAdded(evs, "user")[0]
	ids, rows := tfRows(t, c, tid)
	if len(ids) == 0 || ids[0] != u {
		t.Fatalf("after failed turn: %v", ids)
	}
	for _, id := range ids[1:] {
		t.Logf("failed turn left row %s: %v", id, rows[id]["message"])
	}

	// regenerate:true with no message id on an idle thread generates from
	// the conversation end: a fresh assistant row under the path's tail.
	mark := tfSend(ws, "generate_response", map[string]any{"threadId": tid, "model": model, "regenerate": true, "enabledMCPServerIds": []any{}})
	evs = turnEvents(t, ws, mark, tid)
	as := tfAdded(evs, "assistant")
	if len(as) != 1 || len(tfAdded(evs, "user")) != 0 || indexOf(evs, 0, isType("generation_completed")) < 0 {
		t.Fatalf("regenerate rows: %v; types %v", as, evTypes(evs))
	}
	tail := ids[len(ids)-1]
	ids, rows = tfRows(t, c, tid)
	if ids[len(ids)-1] != as[0] || assistantText(rows[as[0]]) != "regen one" || dig(rows[as[0]], "parentId") != tail {
		t.Fatalf("after regenerate: %v", ids)
	}
	a1 := as[0]

	// On an idle thread whose tail is an answer, regenerate:true does NOT
	// replace that answer: it appends another assistant row after it. Clients
	// retry an answer with retryOfMessageId (see the retry test); regenerate
	// alone only replaces the live row of a running turn (see the supersede
	// test).
	mark = tfSend(ws, "generate_response", map[string]any{"threadId": tid, "model": model, "regenerate": true, "enabledMCPServerIds": []any{}})
	evs = turnEvents(t, ws, mark, tid)
	as = tfAdded(evs, "assistant")
	if len(as) != 1 || as[0] == a1 {
		t.Fatalf("second regenerate rows: %v; types %v", as, evTypes(evs))
	}
	ids, rows = tfRows(t, c, tid)
	if len(ids) < 2 || ids[len(ids)-2] != a1 || ids[len(ids)-1] != as[0] || dig(rows[as[0]], "parentId") != a1 || assistantText(rows[as[0]]) != "regen two" {
		t.Fatalf("after idle regenerate: %v", ids)
	}
}

func TestThreadFlowEditBranchesTheTree(t *testing.T) {
	c := newClient(t)
	llm := ctLLM(t)
	_, model := ctProvider(t, c, llm, "custom")
	tid := str(ctThread(t, c, map[string]any{"model": model})["id"])
	ws := wsDial(t, "/ws/threads")
	llm.On(tfStream("ct-edit-one"), mockllm.Reply{Text: "answer one"})
	llm.On(tfStream("ct-edit-two"), mockllm.Reply{Text: "answer two"})
	llm.On(tfStream("ct-edit-new"), mockllm.Reply{Text: "answer edited"})

	// route: WS /ws/threads
	u1, a1, _ := tfTurn(t, ws, tid, model, "ct-edit-one")
	u2, a2, _ := tfTurn(t, ws, tid, model, "ct-edit-two")
	ids, rows := tfRows(t, c, tid)
	if !tfEq(ids, []string{u1, a1, u2, a2}) {
		t.Fatalf("before edit: %v", ids)
	}
	if all := tfAll(t, c, tid); !tfEq(all, ids) {
		t.Fatalf("all rows before edit: %v", all)
	}
	// Ordering: each row's parent is the previous one, and depth counts up.
	for i, id := range ids {
		var parent any
		if i > 0 {
			parent = ids[i-1]
		}
		if dig(rows[id], "parentId") != parent || dig(rows[id], "depth") != float64(i) {
			t.Fatalf("row %d: parent %v depth %v", i, dig(rows[id], "parentId"), dig(rows[id], "depth"))
		}
	}

	// Edit the first user message: the new user row takes its slot (same
	// parent, same depth) and the turn continues from there.
	mark := tfSend(ws, "generate_response", map[string]any{"threadId": tid, "model": model, "replaceMessageId": u1,
		"userMessage": tfUser("ct-edit-new"), "enabledMCPServerIds": []any{}})
	evs := turnEvents(t, ws, mark, tid)
	us, as := tfAdded(evs, "user"), tfAdded(evs, "assistant")
	if len(us) != 1 || len(as) != 1 {
		t.Fatalf("edit rows: users %v assistants %v; types %v", us, as, evTypes(evs))
	}
	nu, na := us[0], as[0]
	ua := evs[indexOf(evs, 0, func(m map[string]any) bool { return m["type"] == "message_added" && dig(m, "data", "id") == nu })]
	assertShape(t, "edited user message_added", ua, obj{"data": obj{"parentId": "null", "depth": 0.0,
		"message": obj{"role": "user", "parts": arr{obj{"type": "text", "text": "ct-edit-new"}}}}})
	ids, rows = tfRows(t, c, tid)
	if !tfEq(ids, []string{nu, na}) || assistantText(rows[na]) != "answer edited" || dig(rows[na], "parentId") != nu {
		t.Fatalf("after edit: %v", ids)
	}
	if ap := t2ActivePath(t, c, tid); !tfEq(ap, []string{nu, na}) {
		t.Fatalf("activePath after edit: %v", ap)
	}
	// The replaced branch stays stored.
	if all := tfAll(t, c, tid); !tfEq(all, []string{u1, a1, u2, a2, nu, na}) {
		t.Fatalf("all rows after edit: %v", all)
	}
	// The edited request does not carry the replaced branch.
	r, ok := llm.WaitFor(time.Second, tfStream("ct-edit-new"))
	if !ok || strings.Contains(string(r.Body), "ct-edit-two") || strings.Contains(string(r.Body), "ct-edit-one") {
		t.Fatalf("edit request carries the old branch: %.400s", r.Body)
	}

	// Switching back to the original user message restores its whole tail.
	v := c.post("/api/messages/"+esc(nu)+"/switch-version", map[string]any{"direction": "prev"}).Want(200).Obj()
	if ap := t2Strs(v["activePath"].([]any)); !tfEq(ap, []string{u1, a1, u2, a2}) {
		t.Fatalf("switch back to the original branch: %v", ap)
	}
	if ids, _ := tfRows(t, c, tid); !tfEq(ids, []string{u1, a1, u2, a2}) {
		t.Fatalf("messages after switching back: %v", ids)
	}
	// And forward again restores the edited branch's tail.
	v = c.post("/api/messages/"+esc(u1)+"/switch-version", map[string]any{"direction": "next"}).Want(200).Obj()
	if ap := t2Strs(v["activePath"].([]any)); !tfEq(ap, []string{nu, na}) {
		t.Fatalf("switch forward to the edited branch: %v", ap)
	}

	// Branching from the edited branch copies only the active path.
	// route: POST /api/threads/:id/branch
	br := c.post("/api/threads/"+esc(tid)+"/branch", map[string]any{"targetMessageId": na}).Want(201).Obj()
	t.Cleanup(func() { c.del("/api/threads/" + esc(str(br["id"]))) })
	ms := br["messages"].([]any)
	if len(ms) != 2 || dig(ms[0], "message", "parts", 0, "text") != "ct-edit-new" || assistantText(ms[1]) != "answer edited" {
		t.Fatalf("branch of the edited path: %v", ms)
	}
}

func TestThreadFlowStopMidStream(t *testing.T) {
	c := newClient(t)
	llm := ctLLM(t)
	_, model := ctProvider(t, c, llm, "custom")
	tid := str(ctThread(t, c, map[string]any{"model": model})["id"])
	ws := wsDial(t, "/ws/threads")
	other := wsDial(t, "/ws/threads")
	llm.On(tfStream("ct-stop-turn"), mockllm.Reply{Text: "partial words", Hold: true})

	// route: WS /ws/threads
	omark := other.mark()
	mark := generate(t, ws, tid, model, "ct-stop-turn")
	added := ws.waitFor(mark, 30*time.Second, "assistant message_added", func(m map[string]any) bool {
		return m["type"] == "message_added" && dig(m, "data", "threadId") == tid && dig(m, "data", "message", "role") == "assistant"
	})
	aid := str(dig(added, "data", "id"))
	// Wait until the text has streamed (the reply then holds the stream open).
	ws.waitFor(mark, 30*time.Second, "streamed text", func(m map[string]any) bool {
		if m["type"] != "message_delta" || dig(m, "data", "messageId") != aid {
			return false
		}
		for _, d := range dig(m, "data", "deltas").([]any) {
			if dig(d, "type") == "text_append" {
				return true
			}
		}
		return false
	})

	// Fan-out: the second client sees the same turn.
	other.waitFor(omark, 5*time.Second, "fan-out thread_generating", func(m map[string]any) bool {
		return threadEvent("thread_generating", tid)(m) && dig(m, "data", "isGenerating") == true
	})
	other.waitFor(omark, 5*time.Second, "fan-out message_added", func(m map[string]any) bool {
		return m["type"] == "message_added" && dig(m, "data", "id") == aid
	})
	other.waitFor(omark, 5*time.Second, "fan-out message_delta", func(m map[string]any) bool {
		return m["type"] == "message_delta" && dig(m, "data", "messageId") == aid
	})

	// A client connecting mid-turn learns of it from generating_snapshot.
	late := wsDial(t, "/ws/threads")
	snap := late.waitFor(0, 5*time.Second, "generating_snapshot", isType("generating_snapshot"))
	assertShape(t, "generating_snapshot", snap, obj{"data": obj{"ids": arr{"string"}, "compacting": "array"}})
	if !contains(t2Strs(dig(snap, "data", "ids").([]any)), tid) {
		t.Fatalf("generating_snapshot misses the live thread: %v", snap)
	}
	if th := c.get("/api/threads/" + esc(tid)).Want(200).Obj(); th["isGenerating"] != true {
		t.Fatalf("thread not generating mid-turn: %v", th["isGenerating"])
	}
	// A notice cannot land in a generating thread.
	// route: POST /api/threads/:threadId/notify
	assertShape(t, "notify while generating", c.post("/api/threads/"+esc(tid)+"/notify", map[string]any{"text": "x"}).Want(409).Obj(), obj{"error": "Thread is generating"})

	// Stop: thread_generating false (no reason: a real turn end), then
	// generation_stopped, and the cut-off row is marked stopped.
	smark := tfSend(ws, "stop_generation", map[string]any{"threadId": tid})
	gen := ws.waitFor(smark, 10*time.Second, "thread_generating false", func(m map[string]any) bool {
		return threadEvent("thread_generating", tid)(m) && dig(m, "data", "isGenerating") == false
	})
	if _, has := dig(gen, "data").(map[string]any)["reason"]; has {
		t.Fatalf("a real stop carries a reason: %v", gen)
	}
	ws.waitFor(smark, 10*time.Second, "generation_stopped", func(m map[string]any) bool {
		return m["type"] == "generation_stopped" && dig(m, "data", "threadId") == tid
	})
	ws.waitFor(smark, 10*time.Second, "message_updated stopped", func(m map[string]any) bool {
		return m["type"] == "message_updated" && dig(m, "data", "id") == aid && dig(m, "data", "metadata", "stopped") == true
	})
	other.waitFor(omark, 10*time.Second, "fan-out generation_stopped", func(m map[string]any) bool {
		return m["type"] == "generation_stopped" && dig(m, "data", "threadId") == tid
	})
	tfIdle(t, c, tid)
	// A user stop is not a completion.
	if _, ok := ws.tryWaitFor(mark, 500*time.Millisecond, func(m map[string]any) bool {
		return m["type"] == "generation_completed" && dig(m, "data", "threadId") == tid
	}); ok {
		t.Fatal("generation_completed after a user stop")
	}

	// The partial reply persists, marked stopped, on the active path.
	ids, rows := tfRows(t, c, tid)
	if len(ids) != 2 || ids[1] != aid || dig(rows[aid], "metadata", "stopped") != true {
		t.Fatalf("after stop: %v %v", ids, rows[aid])
	}
	if txt := assistantText(rows[aid]); !strings.HasPrefix("partial words", txt) {
		t.Fatalf("stopped text %q", txt)
	}
	// Reconnect after the turn: the snapshot no longer lists it.
	again := wsDial(t, "/ws/threads")
	snap = again.waitFor(0, 5*time.Second, "generating_snapshot", isType("generating_snapshot"))
	if contains(t2Strs(dig(snap, "data", "ids").([]any)), tid) {
		t.Fatalf("stopped thread still in generating_snapshot")
	}
	// The thread takes a new turn after a stop.
	llm.On(tfStream("ct-after-stop"), mockllm.Reply{Text: "back again"})
	tfTurn(t, ws, tid, model, "ct-after-stop")
}

func TestThreadFlowStopIdleIsReset(t *testing.T) {
	c := newClient(t)
	tid := str(ctThread(t, c, nil)["id"])
	ws := wsDial(t, "/ws/threads")
	// route: WS /ws/threads
	mark := tfSend(ws, "stop_generation", map[string]any{"threadId": tid})
	ev := ws.waitFor(mark, 5*time.Second, "reset thread_generating", func(m map[string]any) bool {
		return threadEvent("thread_generating", tid)(m)
	})
	assertShape(t, "reset", ev, obj{"data": obj{"id": tid, "isGenerating": false, "reason": "reset"}})
	if _, ok := ws.tryWaitFor(mark, 300*time.Millisecond, func(m map[string]any) bool {
		return m["type"] == "generation_stopped" && dig(m, "data", "threadId") == tid
	}); ok {
		t.Fatal("generation_stopped for a thread that was not generating")
	}
	// An unknown thread gets the same reset.
	mark = tfSend(ws, "stop_generation", map[string]any{"threadId": "ct-no-such-thread"})
	ws.waitFor(mark, 5*time.Second, "reset unknown", func(m map[string]any) bool {
		return threadEvent("thread_generating", "ct-no-such-thread")(m) && dig(m, "data", "reason") == "reset"
	})
}

func TestThreadFlowRetryDuringGenerationSupersedes(t *testing.T) {
	c := newClient(t)
	llm := ctLLM(t)
	_, model := ctProvider(t, c, llm, "custom")
	tid := str(ctThread(t, c, map[string]any{"model": model})["id"])
	ws := wsDial(t, "/ws/threads")
	llm.Once(tfStream("ct-supersede"), mockllm.Reply{Text: "stalled", Hold: true})
	llm.On(tfStream("ct-supersede"), mockllm.Reply{Text: "fresh answer"})

	// route: WS /ws/threads
	mark := generate(t, ws, tid, model, "ct-supersede")
	added := ws.waitFor(mark, 30*time.Second, "held assistant", func(m map[string]any) bool {
		return m["type"] == "message_added" && dig(m, "data", "threadId") == tid && dig(m, "data", "message", "role") == "assistant"
	})
	held := str(dig(added, "data", "id"))
	if _, ok := llm.WaitFor(10*time.Second, tfStream("ct-supersede")); !ok {
		t.Fatal("held request never reached the model")
	}

	// A regenerate mid-turn retries the live assistant row: the running turn
	// is superseded (no isGenerating:false, no generation_stopped in between)
	// and the new turn completes.
	rmark := tfSend(ws, "generate_response", map[string]any{"threadId": tid, "model": model, "regenerate": true, "enabledMCPServerIds": []any{}})
	done := ws.waitFor(rmark, 60*time.Second, "superseding turn completed", func(m map[string]any) bool {
		return m["type"] == "generation_completed" && dig(m, "data", "threadId") == tid
	})
	tfIdle(t, c, tid)
	var stoppedEv, falseBeforeDone bool
	for _, m := range ws.since(rmark) {
		if m["type"] == "generation_stopped" && dig(m, "data", "threadId") == tid {
			stoppedEv = true
		}
		if m["type"] == "generation_completed" && dig(m, "data", "threadId") == tid {
			break
		}
		if threadEvent("thread_generating", tid)(m) && dig(m, "data", "isGenerating") == false {
			falseBeforeDone = true
		}
	}
	if stoppedEv || falseBeforeDone {
		t.Fatalf("superseded turn broadcast an end (stopped=%v, generating:false=%v); types %v", stoppedEv, falseBeforeDone, evTypes(ws.since(rmark)))
	}
	na := str(dig(done, "data", "assistantMessageId"))
	if na == "" || na == held {
		t.Fatalf("superseding turn's assistant %q (held %s)", na, held)
	}
	ids, rows := tfRows(t, c, tid)
	if len(ids) != 2 || ids[1] != na || assistantText(rows[na]) != "fresh answer" {
		t.Fatalf("after supersede: %v", ids)
	}
	// The superseded row is kept as a sibling version.
	v := c.post("/api/messages/"+esc(na)+"/switch-version", map[string]any{"toMessageId": held}).Want(200).Obj()
	if ap := t2Strs(v["activePath"].([]any)); len(ap) != 2 || ap[1] != held {
		t.Fatalf("superseded version: %v", ap)
	}
}

func TestThreadFlowSteering(t *testing.T) {
	c := newClient(t)
	llm := ctLLM(t)
	_, model := ctProvider(t, c, llm, "custom")
	tid := str(ctThread(t, c, map[string]any{"model": model})["id"])
	ws := wsDial(t, "/ws/threads")
	llm.On(tfStream("ct-steer-in"), mockllm.Reply{Text: "noted the steer"})
	llm.On(tfStream("ct-steer-base"), mockllm.Reply{Text: "a slow answer that streams for a while", ChunkSize: 2, Delay: 60 * time.Millisecond})

	// route: WS /ws/threads
	mark := generate(t, ws, tid, model, "ct-steer-base")
	first := ws.waitFor(mark, 30*time.Second, "first assistant", func(m map[string]any) bool {
		return m["type"] == "message_added" && dig(m, "data", "threadId") == tid && dig(m, "data", "message", "role") == "assistant"
	})
	a1 := str(dig(first, "data", "id"))
	// A plain generate_response while the thread is generating is folded
	// into the running turn as a steering message, not a second turn.
	smark := generate(t, ws, tid, model, "ct-steer-in now")
	steer := ws.waitFor(smark, 10*time.Second, "steering message_added", func(m map[string]any) bool {
		return m["type"] == "message_added" && dig(m, "data", "threadId") == tid && dig(m, "data", "message", "role") == "user"
	})
	assertShape(t, "steer row", steer, obj{"data": obj{"parentId": a1, "metadata": obj{"steering": true},
		"message": obj{"parts": arr{obj{"type": "text", "text": "ct-steer-in now"}}}}})
	sid := str(dig(steer, "data", "id"))
	evs := turnEvents(t, ws, mark, tid)
	if n := len(tfAdded(evs, "user")); n != 2 {
		t.Fatalf("%d user rows, want the original and the steer; types %v", n, evTypes(evs))
	}
	// One turn: one generation_completed, and the thread never reads idle
	// before it.
	nDone, offEarly := 0, false
	for _, m := range evs {
		if m["type"] == "generation_completed" {
			nDone++
		}
		if nDone == 0 && m["type"] == "thread_generating" && dig(m, "data", "isGenerating") == false {
			offEarly = true
		}
	}
	if nDone != 1 || offEarly {
		t.Fatalf("steered turn: %d completions, idle before completion=%v; types %v", nDone, offEarly, evTypes(evs))
	}
	// The continuation renders below the interjection.
	ids, rows := tfRows(t, c, tid)
	if len(ids) != 4 || ids[1] != a1 || ids[2] != sid || assistantText(rows[ids[3]]) != "noted the steer" || dig(rows[ids[3]], "parentId") != sid {
		t.Fatalf("after steer: %v", ids)
	}
	if _, ok := llm.WaitFor(time.Second, tfStream("ct-steer-in")); !ok {
		t.Fatal("the steering message never reached the model")
	}

	// steer_generation on an idle thread falls back to a normal turn.
	llm.On(tfStream("ct-steer-idle"), mockllm.Reply{Text: "plain turn"})
	mark = tfSend(ws, "steer_generation", map[string]any{"threadId": tid, "model": model, "userMessage": tfUser("ct-steer-idle"), "enabledMCPServerIds": []any{}})
	evs = turnEvents(t, ws, mark, tid)
	us := tfAdded(evs, "user")
	if len(us) != 1 || indexOf(evs, 0, isType("generation_completed")) < 0 {
		t.Fatalf("idle steer: %v; types %v", us, evTypes(evs))
	}
	_, rows = tfRows(t, c, tid)
	if dig(rows[us[0]], "metadata", "steering") == true {
		t.Fatal("idle steer row marked steering")
	}
}

func TestThreadFlowModelFallbackAndErrors(t *testing.T) {
	c := newClient(t)
	llm := ctLLM(t)
	_, model := ctProvider(t, c, llm, "custom")
	tid := str(ctThread(t, c, map[string]any{"model": model})["id"])
	ws := wsDial(t, "/ws/threads")
	llm.On(tfStream("ct-thread-model"), mockllm.Reply{Text: "used the thread model"})

	// route: WS /ws/threads
	// No model in the payload: the thread's model is used.
	mark := tfSend(ws, "generate_response", map[string]any{"threadId": tid, "userMessage": tfUser("ct-thread-model"), "enabledMCPServerIds": []any{}})
	evs := turnEvents(t, ws, mark, tid)
	if i := indexOf(evs, 0, isType("generation_completed")); i < 0 || dig(evs[i], "data", "model") != "mock-custom" {
		t.Fatalf("thread-model turn; types %v", evTypes(evs))
	}

	// A frame that is not JSON gets an error reply on the same socket.
	mark = ws.mark()
	tfSendRaw(t, ws, "not json {")
	ev := ws.waitFor(mark, 5*time.Second, "error reply", isType("error"))
	assertShape(t, "error reply", ev, obj{"data": obj{"error": "string"}})

	// Retrying a message that does not exist fails the turn without
	// leaving the thread generating.
	mark = tfSend(ws, "generate_response", map[string]any{"threadId": tid, "model": model, "retryOfMessageId": "ct-no-such-message", "enabledMCPServerIds": []any{}})
	ws.waitFor(mark, 15*time.Second, "error for bad retry", func(m map[string]any) bool {
		return (m["type"] == "error" || m["type"] == "generation_error") || (threadEvent("thread_generating", tid)(m) && dig(m, "data", "isGenerating") == false)
	})
	tfIdle(t, c, tid)
	if ids, _ := tfRows(t, c, tid); len(ids) != 2 {
		t.Fatalf("bad retry changed the thread: %v", ids)
	}
	// Editing a message that does not exist: same.
	mark = tfSend(ws, "generate_response", map[string]any{"threadId": tid, "model": model, "replaceMessageId": "ct-no-such-message",
		"userMessage": tfUser("ct-bad-edit"), "enabledMCPServerIds": []any{}})
	ws.waitFor(mark, 15*time.Second, "error for bad edit", isType("error", "generation_error"))
	tfIdle(t, c, tid)
	if ids, _ := tfRows(t, c, tid); len(ids) != 2 {
		t.Fatalf("bad edit changed the thread: %v", ids)
	}
}
