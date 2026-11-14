//go:build contract

package contract

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

func TestMessagesReactions(t *testing.T) {
	c := newClient(t)
	ws := wsDial(t, "/ws/threads")
	tid := str(ctThread(t, c, nil)["id"])
	mid := t2Notify(t, c, tid, "ct react to me")
	path := "/api/messages/" + esc(mid) + "/reactions"

	// route: POST /api/messages/:messageId/reactions
	for _, bad := range []map[string]any{{}, {"emoji": "x", "op": "add"}, {"emoji": "👍 ", "op": "add"}, {"emoji": 5, "op": "add"}, {"emoji": strings.Repeat("👍", 20), "op": "add"}} {
		assertShape(t, "bad emoji", c.post(path, bad).Want(400).Obj(), obj{"error": "Invalid emoji"})
	}
	c.post(path, map[string]any{"emoji": "👍", "op": "toggle"}).Want(400)
	c.post(path, map[string]any{"emoji": "👍"}).Want(400)
	assertShape(t, "unknown message", c.post("/api/messages/ct-no-such-message/reactions", map[string]any{"emoji": "👍", "op": "add"}).Want(404).Obj(), obj{"error": "Message not found"})

	mark := ws.mark()
	v := c.post(path, map[string]any{"emoji": "👍", "op": "add"}).Want(200).Obj()
	assertShape(t, "add", v, obj{"id": mid, "threadId": tid, "message": obj{"role": "assistant"},
		"metadata": obj{"reactions": arr{obj{"emoji": "👍", "reactedAt": "number|string"}}}})
	// route: WS /ws/threads
	ws.waitFor(mark, 5*time.Second, "message_updated reaction", func(m map[string]any) bool {
		rs, _ := dig(m, "data", "metadata", "reactions").([]any)
		return m["type"] == "message_updated" && dig(m, "data", "id") == mid && len(rs) == 1
	})
	// Adding the same emoji again is idempotent.
	v = c.post(path, map[string]any{"emoji": "👍", "op": "add"}).Want(200).Obj()
	if rs := dig(v, "metadata", "reactions").([]any); len(rs) != 1 {
		t.Fatalf("duplicate add: %v", rs)
	}
	v = c.post(path, map[string]any{"emoji": "❤️", "op": "add"}).Want(200).Obj()
	if rs := dig(v, "metadata", "reactions").([]any); len(rs) != 2 || dig(rs[1], "emoji") != "❤️" {
		t.Fatalf("second emoji: %v", rs)
	}
	// Persisted.
	msgs := c.get("/api/threads/" + esc(tid) + "/messages").Want(200).Arr()
	if rs, _ := dig(msgs[0], "metadata", "reactions").([]any); len(rs) != 2 {
		t.Fatalf("persisted reactions: %v", dig(msgs[0], "metadata"))
	}
	v = c.post(path, map[string]any{"emoji": "👍", "op": "remove"}).Want(200).Obj()
	if rs := dig(v, "metadata", "reactions").([]any); len(rs) != 1 || dig(rs[0], "emoji") != "❤️" {
		t.Fatalf("remove: %v", rs)
	}
	// Removing an absent emoji is a no-op.
	v = c.post(path, map[string]any{"emoji": "👍", "op": "remove"}).Want(200).Obj()
	if rs := dig(v, "metadata", "reactions").([]any); len(rs) != 1 {
		t.Fatalf("remove absent: %v", rs)
	}
	// At most 12 distinct reactions.
	more := []string{"😀", "😂", "🎉", "🔥", "👀", "🙏", "💯", "🚀", "😮", "😢", "👏", "🤔"}
	code := 0
	for _, e := range more {
		r := c.post(path, map[string]any{"emoji": e, "op": "add"})
		if r.Status != 200 {
			code = r.Status
			break
		}
	}
	if code != 409 {
		t.Fatalf("13th reaction: status %d, want 409", code)
	}
	if rs, _ := dig(c.get("/api/threads/"+esc(tid)+"/messages").Want(200).Arr()[0], "metadata", "reactions").([]any); len(rs) != 12 {
		t.Fatalf("%d reactions after the cap", len(rs))
	}
}

func TestMessagesRollbackValidation(t *testing.T) {
	c := newClient(t)
	tid := str(ctThread(t, c, nil)["id"])
	mid := t2Notify(t, c, tid, "ct no snapshot")
	// route: POST /api/messages/:messageId/rollback
	path := "/api/messages/" + esc(mid) + "/rollback"
	c.post(path, map[string]any{}).Want(400)
	assertShape(t, "bad mode", c.post(path, map[string]any{"mode": "everything"}).Want(400).Obj(), obj{"error": "string"})
	assertShape(t, "unknown", c.post("/api/messages/ct-no-such-message/rollback", map[string]any{"mode": "files-only"}).Want(404).Obj(), obj{"error": "Message not found"})
	// A message the turn did not snapshot cannot be rolled back.
	assertShape(t, "no snapshot", c.post(path, map[string]any{"mode": "files-only"}).Want(400).Obj(),
		obj{"error": "No snapshot associated with this message. Cannot rollback."})
	c.post(path, map[string]any{"mode": "files-and-messages"}).Want(400)
	// Nothing was deleted.
	if n := len(c.get("/api/threads/" + esc(tid) + "/messages").Want(200).Arr()); n != 1 {
		t.Fatalf("%d messages after refused rollback", n)
	}
}

func TestMessagesTrace(t *testing.T) {
	c := newClient(t)
	llm := ctLLM(t)
	_, model := ctProvider(t, c, llm, "custom")
	tid := str(ctThread(t, c, map[string]any{"model": model})["id"])
	ws := wsDial(t, "/ws/threads")
	llm.On(tfStream("ct-trace-turn"), mockllm.Reply{Text: "traced"})
	_, aid, _ := tfTurn(t, ws, tid, model, "ct-trace-turn")

	// route: GET /api/threads/:threadId/traces
	var traces []any
	eventually(t, 10*time.Second, "a trace for the turn", func() bool {
		traces, _ = c.get("/api/threads/" + esc(tid) + "/traces").Want(200).Obj()["traces"].([]any)
		return len(traces) > 0
	})
	b, _ := json.Marshal(traces[0])
	t.Logf("trace[0]: %.600s", b)
	assertShape(t, "trace", traces[0], obj{"id": "string", "messageId": "string", "threadId": tid, "status": "completed", "turnEndReason": "stop"})
	tmid := str(dig(traces[0], "messageId"))
	if tmid != aid {
		t.Fatalf("trace messageId %q is not the turn's assistant %q", tmid, aid)
	}
	// route: GET /api/messages/:messageId/trace
	tr := c.get("/api/messages/" + esc(tmid) + "/trace").Want(200).Obj()
	b, _ = json.Marshal(tr)
	t.Logf("trace: %.800s", b)
	assertShape(t, "message trace", tr, obj{"op": obj{"id": "string", "messageId": tmid, "threadId": tid, "status": "completed",
		"model": model, "surface": "chat", "inputTokens": "number", "outputTokens": "number", "stepCount": 1.0}, "steps": arr{"object"}})
	r := c.get("/api/messages/" + esc(tmid) + "/trace?format=tree").Want(200)
	if !strings.HasPrefix(r.Header.Get("Content-Type"), "text/plain") || len(r.Body) == 0 {
		t.Fatalf("tree: %q %q", r.Header.Get("Content-Type"), r.Body)
	}
	// limit is honored.
	if n := len(c.get("/api/threads/" + esc(tid) + "/traces?limit=1").Want(200).Obj()["traces"].([]any)); n != 1 {
		t.Fatalf("limit=1 returned %d", n)
	}
}
