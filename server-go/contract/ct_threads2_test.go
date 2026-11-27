//go:build contract

package contract

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// t2Notify appends a plain assistant text message through the notify
// route and returns its id.
func t2Notify(t *testing.T, c *ctClient, tid, text string) string {
	t.Helper()
	v := c.post("/api/threads/"+esc(tid)+"/notify", map[string]any{"text": text}).Want(200).Obj()
	return str(v["messageId"])
}

// t2Inject appends a message with arbitrary parts through the dev-only
// inject-test-message route and returns its id.
func t2Inject(t *testing.T, c *ctClient, tid, role string, parts ...any) string {
	t.Helper()
	v := c.post("/api/threads/"+esc(tid)+"/inject-test-message", map[string]any{"role": role, "parts": parts}).Want(200).Obj()
	assertShape(t, "inject-test-message", v, obj{"success": true, "messageId": "string"})
	return str(v["messageId"])
}

func t2Text(s string) map[string]any { return map[string]any{"type": "text", "text": s} }

// t2ActivePath returns the thread's metadata.activePath.
func t2ActivePath(t *testing.T, c *ctClient, tid string) []string {
	t.Helper()
	th := c.get("/api/threads/" + esc(tid)).Want(200).Obj()
	var out []string
	ap, _ := dig(th, "metadata", "activePath").([]any)
	for _, x := range ap {
		out = append(out, str(x))
	}
	return out
}

// t2TempFile writes data to a file in a fresh temp dir (the server runs on
// the same machine as the suite) and returns its path.
func t2TempFile(t *testing.T, name string, data []byte) string {
	t.Helper()
	dir := t.TempDir()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// A 1x1 transparent PNG.
var t2PNG, _ = base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNkYAAAAAYAAjCB0C8AAAAASUVORK5CYII=")

func TestThreads2Goal(t *testing.T) {
	c := newClient(t)
	ws := wsDial(t, "/ws/threads")
	th := ctThread(t, c, nil)
	tid := str(th["id"])
	if th["model"] != nil {
		t.Fatalf("thread created without a model has model %v", th["model"])
	}

	// route: GET /api/threads/:id/goal
	v := c.get("/api/threads/" + esc(tid) + "/goal").Want(200).Obj()
	assertShape(t, "no goal", v, obj{"goal": "null", "active": false})
	// An unknown thread reads as "no goal", not 404.
	assertShape(t, "unknown thread goal", c.get("/api/threads/ct-no-such-thread/goal").Want(200).Obj(), obj{"goal": "null", "active": false})

	// route: PUT /api/threads/:id/goal
	assertShape(t, "no condition", c.put("/api/threads/"+esc(tid)+"/goal", map[string]any{}).Want(400).Obj(), obj{"error": "condition is required"})
	c.put("/api/threads/"+esc(tid)+"/goal", map[string]any{"condition": "   "}).Want(400)
	c.put("/api/threads/ct-no-such-thread/goal", map[string]any{"condition": "x"}).Want(404)

	// The thread has no model, so setting a goal starts no turn.
	mark := ws.mark()
	set := c.put("/api/threads/"+esc(tid)+"/goal", map[string]any{"condition": "  ct goal holds  "}).Want(200).Obj()
	assertShape(t, "set goal", set, obj{"started": false, "goal": obj{"condition": "ct goal holds", "setAt": "number", "turnsEvaluated": 0.0}})
	setAt := dig(set, "goal", "setAt")
	// route: WS /ws/threads
	ev := ws.waitFor(mark, 5*time.Second, "goal_updated", func(m map[string]any) bool {
		return m["type"] == "goal_updated" && dig(m, "data", "threadId") == tid
	})
	assertShape(t, "goal_updated", ev, obj{"timestamp": "string", "data": obj{"threadId": tid, "goal": obj{"condition": "ct goal holds"}}})
	assertShape(t, "goal after set", c.get("/api/threads/"+esc(tid)+"/goal").Want(200).Obj(), obj{"active": true, "goal": obj{"condition": "ct goal holds"}})
	// The goal lives in the thread's metadata.
	if dig(c.get("/api/threads/"+esc(tid)).Want(200).Obj(), "metadata", "goal", "condition") != "ct goal holds" {
		t.Fatalf("goal not in thread metadata")
	}

	// Pause keeps the goal (same setAt) and stamps pausedAt.
	p := c.put("/api/threads/"+esc(tid)+"/goal", map[string]any{"condition": "ignored", "paused": true}).Want(200).Obj()
	assertShape(t, "paused goal", p, obj{"started": false, "goal": obj{"condition": "ct goal holds", "setAt": setAt, "pausedAt": "number"}})
	p = c.put("/api/threads/"+esc(tid)+"/goal", map[string]any{"condition": "ignored", "paused": false}).Want(200).Obj()
	if _, has := dig(p, "goal").(map[string]any)["pausedAt"]; has {
		t.Fatalf("unpaused goal still has pausedAt: %v", p)
	}
	// Edit keeps the goal and replaces only its condition.
	e := c.put("/api/threads/"+esc(tid)+"/goal", map[string]any{"condition": "ct goal edited", "edit": true}).Want(200).Obj()
	assertShape(t, "edited goal", e, obj{"started": false, "goal": obj{"condition": "ct goal edited", "setAt": setAt}})

	// route: DELETE /api/threads/:id/goal
	mark = ws.mark()
	assertShape(t, "clear goal", c.del("/api/threads/"+esc(tid)+"/goal").Want(200).Obj(), obj{"cleared": "ct goal edited"})
	ws.waitFor(mark, 5*time.Second, "goal_updated null", func(m map[string]any) bool {
		return m["type"] == "goal_updated" && dig(m, "data", "threadId") == tid && dig(m, "data", "goal") == nil
	})
	assertShape(t, "goal after clear", c.get("/api/threads/"+esc(tid)+"/goal").Want(200).Obj(), obj{"goal": "null", "active": false})
	assertShape(t, "clear again", c.del("/api/threads/"+esc(tid)+"/goal").Want(200).Obj(), obj{"cleared": "null"})
}

func TestThreads2GoalStartsTurn(t *testing.T) {
	c := newClient(t)
	llm := ctLLM(t)
	_, model := ctProvider(t, c, llm, "custom")
	th := ctThread(t, c, nil)
	tid := str(th["id"])
	ws := wsDial(t, "/ws/threads")
	llm.On(mockllm.MatchUserText("ct-goal-turn"), mockllm.Reply{Text: "working on it"})
	// The evaluator (tool model) is asked afterwards; answer "met" so no
	// further turn starts.
	llm.SetDefault(mockllm.Reply{Text: `{"met": true, "reason": "ct done"}`})

	// route: PUT /api/threads/:id/goal
	mark := ws.mark()
	v := c.put("/api/threads/"+esc(tid)+"/goal", map[string]any{"condition": "ct-goal-turn finished", "model": model}).Want(200).Obj()
	assertShape(t, "goal with model", v, obj{"started": true, "goal": obj{"condition": "ct-goal-turn finished"}})
	// route: WS /ws/threads
	evs := turnEvents(t, ws, mark, tid)
	user := indexOf(evs, 0, func(m map[string]any) bool {
		return m["type"] == "message_added" && dig(m, "data", "message", "role") == "user"
	})
	if user < 0 || !strings.Contains(str(dig(evs[user], "data", "message", "parts", 0, "text")), "ct-goal-turn finished") {
		t.Fatalf("goal turn has no user message carrying the condition; types %v", evTypes(evs))
	}
	if !strings.HasPrefix(str(dig(evs[user], "data", "message", "parts", 0, "text")), "Work toward this goal until it holds:") {
		t.Fatalf("goal directive text %q", dig(evs[user], "data", "message", "parts", 0, "text"))
	}
	c.del("/api/threads/" + esc(tid) + "/goal").Want(200)
}

func TestThreads2Loop(t *testing.T) {
	c := newClient(t)
	ws := wsDial(t, "/ws/threads")
	th := ctThread(t, c, nil)
	tid := str(th["id"])

	// route: GET /api/threads/:id/loop
	assertShape(t, "no loop", c.get("/api/threads/"+esc(tid)+"/loop").Want(200).Obj(), obj{"loop": "null", "active": false})

	// route: PUT /api/threads/:id/loop
	assertShape(t, "no prompt", c.put("/api/threads/"+esc(tid)+"/loop", map[string]any{}).Want(400).Obj(), obj{"error": "prompt is required"})
	c.put("/api/threads/ct-no-such-thread/loop", map[string]any{"prompt": "x"}).Want(404)

	// Every PUT replaces the loop; DELETE stops it at the end so the
	// 20 s scheduler never fires (the thread has no model anyway).
	t.Cleanup(func() { c.del("/api/threads/" + esc(tid) + "/loop") })
	mark := ws.mark()
	v := c.put("/api/threads/"+esc(tid)+"/loop", map[string]any{"prompt": "5m ct check the deploy"}).Want(200).Obj()
	assertShape(t, "leading interval", v, obj{"interval": "5m", "loop": obj{"prompt": "ct check the deploy", "intervalMs": 300000.0, "startedAt": "number", "iterations": 0.0}})
	// route: WS /ws/threads
	ev := ws.waitFor(mark, 5*time.Second, "loop_updated", func(m map[string]any) bool {
		return m["type"] == "loop_updated" && dig(m, "data", "threadId") == tid
	})
	assertShape(t, "loop_updated", ev, obj{"timestamp": "string", "data": obj{"threadId": tid, "loop": obj{"prompt": "ct check the deploy"}}})
	assertShape(t, "loop active", c.get("/api/threads/"+esc(tid)+"/loop").Want(200).Obj(), obj{"active": true, "loop": obj{"intervalMs": 300000.0}})

	v = c.put("/api/threads/"+esc(tid)+"/loop", map[string]any{"prompt": "ct poll every 2 hours"}).Want(200).Obj()
	assertShape(t, "trailing interval", v, obj{"interval": "2h", "loop": obj{"prompt": "ct poll", "intervalMs": 7200000.0}})
	// intervalMs wins over the text, rounded to minutes and clamped to [1m, 1d].
	v = c.put("/api/threads/"+esc(tid)+"/loop", map[string]any{"prompt": "ct fast", "intervalMs": 1000}).Want(200).Obj()
	assertShape(t, "clamped low", v, obj{"interval": "1m", "loop": obj{"prompt": "ct fast", "intervalMs": 60000.0}})
	v = c.put("/api/threads/"+esc(tid)+"/loop", map[string]any{"prompt": "ct slow", "intervalMs": 10 * 86400000}).Want(200).Obj()
	assertShape(t, "clamped high", v, obj{"interval": "1d", "loop": obj{"intervalMs": 86400000.0}})
	// No interval at all: one minute.
	v = c.put("/api/threads/"+esc(tid)+"/loop", map[string]any{"prompt": "ct plain"}).Want(200).Obj()
	assertShape(t, "default interval", v, obj{"interval": "10m", "loop": obj{"prompt": "ct plain", "intervalMs": 600000.0}})

	// route: DELETE /api/threads/:id/loop
	mark = ws.mark()
	assertShape(t, "stop", c.del("/api/threads/"+esc(tid)+"/loop").Want(200).Obj(), obj{"stopped": "ct plain"})
	ws.waitFor(mark, 5*time.Second, "loop_updated stopped", func(m map[string]any) bool {
		return m["type"] == "loop_updated" && dig(m, "data", "threadId") == tid && dig(m, "data", "loop", "stoppedAt") != nil
	})
	// A stopped loop is kept (inactive) with its reason.
	assertShape(t, "stopped loop", c.get("/api/threads/"+esc(tid)+"/loop").Want(200).Obj(), obj{"active": false,
		"loop": obj{"prompt": "ct plain", "stoppedAt": "number", "stoppedReason": "stopped by user"}})
	assertShape(t, "stop again", c.del("/api/threads/"+esc(tid)+"/loop").Want(200).Obj(), obj{"stopped": "ct plain"})
	assertShape(t, "stop unknown", c.del("/api/threads/ct-no-such-thread/loop").Want(200).Obj(), obj{"stopped": "null"})
}

func TestThreads2SidebarPin(t *testing.T) {
	c := newClient(t)
	ws := wsDial(t, "/ws/threads")
	a := str(ctThread(t, c, nil)["id"])
	b := str(ctThread(t, c, nil)["id"])
	t.Cleanup(func() {
		c.put("/api/threads/"+esc(a)+"/sidebar-pin", map[string]any{"slot": nil})
		c.put("/api/threads/"+esc(b)+"/sidebar-pin", map[string]any{"slot": nil})
	})

	// route: PUT /api/threads/:id/sidebar-pin
	for _, bad := range []map[string]any{{}, {"slot": 0}, {"slot": 4}, {"slot": 1.5}, {"slot": "1"}} {
		assertShape(t, "bad slot", c.put("/api/threads/"+esc(a)+"/sidebar-pin", bad).Want(400).Obj(), obj{"error": "string"})
	}
	c.put("/api/threads/ct-no-such-thread/sidebar-pin", map[string]any{"slot": 1}).Want(404)

	mark := ws.mark()
	v := c.put("/api/threads/"+esc(a)+"/sidebar-pin", map[string]any{"slot": 3}).Want(200).Obj()
	assertShape(t, "pin a", v, obj{"thread": obj{"id": a, "sidebarPinSlot": 3.0}, "replacedThreadId": "string|null"})
	// route: WS /ws/threads
	ws.waitFor(mark, 5*time.Second, "thread_updated pin", func(m map[string]any) bool {
		return threadEvent("thread_updated", a)(m) && dig(m, "data", "sidebarPinSlot") == 3.0
	})

	// Taking an occupied slot evicts its thread, and both are broadcast.
	mark = ws.mark()
	v = c.put("/api/threads/"+esc(b)+"/sidebar-pin", map[string]any{"slot": 3}).Want(200).Obj()
	assertShape(t, "pin b", v, obj{"thread": obj{"id": b, "sidebarPinSlot": 3.0}, "replacedThreadId": a})
	ws.waitFor(mark, 5*time.Second, "thread_updated evicted", func(m map[string]any) bool {
		return threadEvent("thread_updated", a)(m) && dig(m, "data", "sidebarPinSlot") == nil
	})
	if got := c.get("/api/threads/" + esc(a)).Want(200).Obj()["sidebarPinSlot"]; got != nil {
		t.Fatalf("evicted thread keeps slot %v", got)
	}
	v = c.put("/api/threads/"+esc(b)+"/sidebar-pin", map[string]any{"slot": nil}).Want(200).Obj()
	assertShape(t, "unpin", v, obj{"thread": obj{"id": b, "sidebarPinSlot": "null"}, "replacedThreadId": "null"})
}

func TestThreads2BatchDelete(t *testing.T) {
	c := newClient(t)
	ws := wsDial(t, "/ws/threads")
	a := str(ctThread(t, c, nil)["id"])
	b := str(ctThread(t, c, nil)["id"])
	marker := uniq("ctbatch")
	p1 := str(ctThread(t, c, map[string]any{"title": marker + " one"})["id"])
	p2 := str(ctThread(t, c, map[string]any{"title": "two " + marker})["id"])

	// route: POST /api/threads/batch-delete
	assertShape(t, "empty", c.post("/api/threads/batch-delete", map[string]any{}).Want(400).Obj(), obj{"error": "string"})
	c.post("/api/threads/batch-delete", map[string]any{"threadIds": []any{}, "titlePattern": "  "}).Want(400)

	mark := ws.mark()
	v := c.post("/api/threads/batch-delete", map[string]any{"threadIds": []any{a, b, "ct-no-such-thread", 7}}).Want(200).Obj()
	assertShape(t, "by ids", v, obj{"deletedCount": 2.0, "deleted": arr{"string"}, "skipped": arr{"string"}})
	if del := v["deleted"].([]any); !(contains(t2Strs(del), a) && contains(t2Strs(del), b)) {
		t.Fatalf("deleted %v", del)
	}
	if sk := t2Strs(v["skipped"].([]any)); len(sk) != 1 || sk[0] != "ct-no-such-thread" {
		t.Fatalf("skipped %v", sk)
	}
	// route: WS /ws/threads
	ws.waitFor(mark, 5*time.Second, "thread_deleted a", threadEvent("thread_deleted", a))
	ws.waitFor(mark, 5*time.Second, "thread_deleted b", threadEvent("thread_deleted", b))
	c.get("/api/threads/" + esc(a)).Want(404)

	// titlePattern is a LIKE substring with %/_ escaped.
	v = c.post("/api/threads/batch-delete", map[string]any{"titlePattern": marker}).Want(200).Obj()
	if v["deletedCount"] != 2.0 || !contains(t2Strs(v["deleted"].([]any)), p1) || !contains(t2Strs(v["deleted"].([]any)), p2) {
		t.Fatalf("by pattern: %v", v)
	}
	// A pattern that matches nothing selects no ids: the same 400 as an empty body.
	c.post("/api/threads/batch-delete", map[string]any{"titlePattern": "ct%no_such" + marker}).Want(400)
}

func t2Strs(xs []any) []string {
	var out []string
	for _, x := range xs {
		out = append(out, str(x))
	}
	return out
}

func TestThreads2Archive(t *testing.T) {
	c := newClient(t)
	// route: POST /api/threads/archive
	v := c.post("/api/threads/archive", nil).Want(200).Obj()
	assertShape(t, "archive", v, obj{"message": "Archive triggered"})
}

func TestThreads2NotifyAndInject(t *testing.T) {
	c := newClient(t)
	ws := wsDial(t, "/ws/threads")
	tid := str(ctThread(t, c, nil)["id"])

	// route: POST /api/threads/:threadId/notify
	assertShape(t, "no text", c.post("/api/threads/"+esc(tid)+"/notify", map[string]any{}).Want(400).Obj(), obj{"error": "text required"})
	c.post("/api/threads/"+esc(tid)+"/notify", map[string]any{"text": "  "}).Want(400)
	c.post("/api/threads/"+esc(tid)+"/notify", map[string]any{"text": strings.Repeat("x", 8001)}).Want(400)
	c.post("/api/threads/ct-no-such-thread/notify", map[string]any{"text": "x"}).Want(404)

	mark := ws.mark()
	v := c.post("/api/threads/"+esc(tid)+"/notify", map[string]any{"text": "  ct notice  "}).Want(200).Obj()
	assertShape(t, "notify", v, obj{"ok": true, "messageId": "string"})
	n1 := str(v["messageId"])
	// route: WS /ws/threads
	ev := ws.waitFor(mark, 5*time.Second, "message_added notice", func(m map[string]any) bool {
		return m["type"] == "message_added" && dig(m, "data", "id") == n1
	})
	assertShape(t, "notice message_added", ev, obj{"data": obj{"threadId": tid, "parentId": "null", "message": obj{"role": "assistant", "parts": arr{obj{"type": "text", "text": "ct notice"}}}}})

	// route: POST /api/threads/:threadId/inject-test-message
	// route: WS /ws/memory
	// NODE-BUG: inject-test-message broadcasts message_added with
	// broadcastToClients, which only reaches /ws/memory sockets, so
	// /ws/threads clients never see the injected row live.
	mem := wsDial(t, "/ws/memory")
	mark = ws.mark()
	mmark := mem.mark()
	u := t2Inject(t, c, tid, "user", t2Text("ct injected user"))
	mem.waitFor(mmark, 5*time.Second, "message_added inject on /ws/memory", func(m map[string]any) bool {
		return m["type"] == "message_added" && dig(m, "data", "id") == u && dig(m, "data", "message", "role") == "user"
	})
	if _, ok := ws.tryWaitFor(mark, 300*time.Millisecond, func(m map[string]any) bool {
		return m["type"] == "message_added" && dig(m, "data", "id") == u
	}); ok {
		t.Fatalf("injected message reached /ws/threads (NODE-BUG fixed?)")
	}
	n2 := t2Notify(t, c, tid, "ct second notice")

	// Notices chain onto the active path: each one's parent is the previous tail.
	msgs := c.get("/api/threads/" + esc(tid) + "/messages").Want(200).Arr()
	if len(msgs) != 3 || dig(msgs[0], "id") != n1 || dig(msgs[1], "id") != u || dig(msgs[2], "id") != n2 {
		t.Fatalf("message order: %v", msgs)
	}
	if dig(msgs[2], "parentId") != u {
		t.Fatalf("second notice parent %v, want %s", dig(msgs[2], "parentId"), u)
	}
	if ap := t2ActivePath(t, c, tid); len(ap) != 3 || ap[0] != n1 || ap[1] != u || ap[2] != n2 {
		t.Fatalf("activePath %v", ap)
	}
	// Role defaults to assistant.
	id := str(c.post("/api/threads/"+esc(tid)+"/inject-test-message", map[string]any{"parts": []any{t2Text("x")}}).Want(200).Obj()["messageId"])
	msgs = c.get("/api/threads/" + esc(tid) + "/messages").Want(200).Arr()
	if dig(msgs[len(msgs)-1], "id") != id || dig(msgs[len(msgs)-1], "message", "role") != "assistant" {
		t.Fatalf("default role: %v", msgs[len(msgs)-1])
	}
	// An unknown thread fails the foreign key.
	c.post("/api/threads/ct-no-such-thread/inject-test-message", map[string]any{"parts": []any{t2Text("x")}}).Want(500)
}

func TestThreads2SendDocument(t *testing.T) {
	c := newClient(t)
	ws := wsDial(t, "/ws/threads")
	tid := str(ctThread(t, c, nil)["id"])
	doc := t2TempFile(t, "ct-report.txt", []byte("ct document"))

	// route: POST /api/threads/:threadId/send-document
	path := "/api/threads/" + esc(tid) + "/send-document"
	assertShape(t, "no filePath", c.post(path, map[string]any{}).Want(400).Obj(), obj{"error": "filePath required"})
	c.post(path, map[string]any{"filePath": doc, "caption": 5}).Want(400)
	c.post(path, map[string]any{"filePath": doc, "caption": strings.Repeat("c", 2001)}).Want(400)
	c.post(path, map[string]any{"filePath": doc, "messageId": ""}).Want(400)
	c.post("/api/threads/ct-no-such-thread/send-document", map[string]any{"filePath": doc}).Want(404)
	assertShape(t, "missing file", c.post(path, map[string]any{"filePath": doc + ".missing"}).Want(404).Obj(), obj{"error": "File not found"})
	assertShape(t, "directory", c.post(path, map[string]any{"filePath": filepath.Dir(doc)}).Want(400).Obj(), obj{"error": "Not a file"})
	// Naming a message when no turn is live: that turn is gone.
	c.post(path, map[string]any{"filePath": doc, "messageId": "ct-stale"}).Want(409)

	mark := ws.mark()
	v := c.post(path, map[string]any{"filePath": doc, "caption": " ct caption "}).Want(200).Obj()
	assertShape(t, "send-document", v, obj{"ok": true, "messageId": "string"})
	mid := str(v["messageId"])
	// route: WS /ws/threads
	ws.waitFor(mark, 5*time.Second, "message_added document", func(m map[string]any) bool {
		return m["type"] == "message_added" && dig(m, "data", "id") == mid
	})
	msgs := c.get("/api/threads/" + esc(tid) + "/messages").Want(200).Arr()
	if len(msgs) != 1 {
		t.Fatalf("%d messages", len(msgs))
	}
	assertShape(t, "document message", msgs[0], obj{"id": mid, "message": obj{"role": "assistant", "parts": arr{}},
		"metadata": obj{"endResources": arr{obj{"type": "file", "path": doc, "title": "ct-report.txt", "description": "ct caption"}}}})
}

func TestThreads2SendPhoto(t *testing.T) {
	c := newClient(t)
	ws := wsDial(t, "/ws/threads")
	tid := str(ctThread(t, c, nil)["id"])
	png := t2TempFile(t, "ct-pixel.png", t2PNG)
	txt := t2TempFile(t, "ct-note.txt", []byte("x"))

	// route: POST /api/threads/:threadId/send-photo
	path := "/api/threads/" + esc(tid) + "/send-photo"
	assertShape(t, "no filePath", c.post(path, map[string]any{}).Want(400).Obj(), obj{"error": "filePath required"})
	c.post("/api/threads/ct-no-such-thread/send-photo", map[string]any{"filePath": png}).Want(404)
	c.post(path, map[string]any{"filePath": png + ".missing.png"}).Want(404)
	c.post(path, map[string]any{"filePath": filepath.Dir(png)}).Want(400)
	assertShape(t, "unsupported", c.post(path, map[string]any{"filePath": txt}).Want(400).Obj(), obj{"error": "string"})

	mark := ws.mark()
	// A messageId that is not a live turn falls back to a new message.
	v := c.post(path, map[string]any{"filePath": png, "caption": "ct pixel", "messageId": "ct-not-live"}).Want(200).Obj()
	assertShape(t, "send-photo", v, obj{"ok": true, "messageId": "string"})
	mid := str(v["messageId"])
	// route: WS /ws/threads
	ws.waitFor(mark, 5*time.Second, "message_added photo", func(m map[string]any) bool {
		return m["type"] == "message_added" && dig(m, "data", "id") == mid
	})
	msgs := c.get("/api/threads/" + esc(tid) + "/messages").Want(200).Arr()
	if len(msgs) != 1 {
		t.Fatalf("%d messages", len(msgs))
	}
	assertShape(t, "photo message", msgs[0], obj{"id": mid, "message": obj{"role": "assistant",
		"parts": arr{obj{"type": "string"}}}})
	parts := dig(msgs[0], "message", "parts").([]any)
	if len(parts) != 2 || dig(parts[0], "type") != "file" || dig(parts[0], "mediaType") != "image/png" || dig(parts[0], "filename") != "ct-pixel.png" ||
		dig(parts[1], "type") != "text" || dig(parts[1], "text") != "ct pixel" {
		t.Fatalf("photo parts: %v", parts)
	}
}

func TestThreads2Branch(t *testing.T) {
	c := newClient(t)
	ws := wsDial(t, "/ws/threads")
	src := ctThread(t, c, map[string]any{"model": "ct-none:m"})
	tid := str(src["id"])
	u1 := t2Inject(t, c, tid, "user", t2Text("ct first question that is quite long indeed"))
	// The default title previews the target message: 30 chars, then "...".
	a1 := t2Notify(t, c, tid, "ct first answer")
	t2Inject(t, c, tid, "user", t2Text("ct second question"))
	t2Notify(t, c, tid, "ct second answer")

	// route: POST /api/threads/:id/branch
	path := "/api/threads/" + esc(tid) + "/branch"
	assertShape(t, "no target", c.post(path, map[string]any{}).Want(400).Obj(), obj{"error": "targetMessageId is required"})
	c.post("/api/threads/ct-no-such-thread/branch", map[string]any{"targetMessageId": a1}).Want(404)
	c.post(path, map[string]any{"targetMessageId": "ct-no-such-message"}).Want(404)

	mark := ws.mark()
	br := c.post(path, map[string]any{"targetMessageId": a1}).Want(201).Obj()
	bid := str(br["id"])
	t.Cleanup(func() { c.del("/api/threads/" + esc(bid)) })
	assertShape(t, "branch", br, obj{"id": "string", "title": "Branch of " + str(src["title"]) + " - ct first answer",
		"model": "ct-none:m", "messages": arr{messageRowShape}})
	if bid == tid {
		t.Fatal("branch reused the source id")
	}
	ms := br["messages"].([]any)
	if len(ms) != 2 || dig(ms[0], "message", "role") != "user" || dig(ms[1], "message", "role") != "assistant" ||
		dig(ms[0], "message", "parts", 0, "text") != "ct first question that is quite long indeed" || dig(ms[1], "message", "parts", 0, "text") != "ct first answer" {
		t.Fatalf("branch messages: %v", ms)
	}
	// Copies get fresh ids and chain onto each other.
	if dig(ms[0], "id") == u1 || dig(ms[1], "id") == a1 || dig(ms[1], "parentId") != dig(ms[0], "id") || dig(ms[0], "parentId") != nil {
		t.Fatalf("branch copies: %v", ms)
	}
	// route: WS /ws/threads
	ws.waitFor(mark, 5*time.Second, "thread_created branch", threadEvent("thread_created", bid))
	if ap := t2ActivePath(t, c, bid); len(ap) != 2 {
		t.Fatalf("branch activePath %v", ap)
	}
	// The source is untouched.
	if n := len(c.get("/api/threads/" + esc(tid) + "/messages").Want(200).Arr()); n != 4 {
		t.Fatalf("source has %d messages", n)
	}
	// An explicit title wins.
	br2 := c.post(path, map[string]any{"targetMessageId": u1, "title": "ct branch title"}).Want(201).Obj()
	t.Cleanup(func() { c.del("/api/threads/" + esc(str(br2["id"]))) })
	if br2["title"] != "ct branch title" || len(br2["messages"].([]any)) != 1 {
		t.Fatalf("titled branch: %v", br2)
	}
}

func TestThreads2Activate(t *testing.T) {
	c := newClient(t)
	tid := str(ctThread(t, c, map[string]any{"model": "ct-none:m"})["id"])
	// route: POST /api/threads/:id/activate
	assertShape(t, "activate", c.post("/api/threads/"+esc(tid)+"/activate", nil).Want(200).Obj(), obj{"success": true})
	c.post("/api/threads/ct-no-such-thread/activate", nil).Want(404)
}

func TestThreads2Switch(t *testing.T) {
	c := newClient(t)
	tid := str(ctThread(t, c, nil)["id"])
	other := str(ctThread(t, c, nil)["id"])
	// route: POST /api/threads/:id/switch
	c.post("/api/threads/ct-no-such-thread/switch", map[string]any{"sourceThreadId": other}).Want(404)
	assertShape(t, "no source", c.post("/api/threads/"+esc(tid)+"/switch", map[string]any{}).Want(400).Obj(), obj{"error": "sourceThreadId is required"})
	// A thread with no Telegram/Discord mapping has nothing to switch.
	assertShape(t, "no mapping", c.post("/api/threads/"+esc(tid)+"/switch", map[string]any{"sourceThreadId": other}).Want(404).Obj(),
		obj{"error": "No channel mapping found for source thread"})
}

func TestThreads2Compact(t *testing.T) {
	c := newClient(t)
	ws := wsDial(t, "/ws/threads")
	// route: POST /api/threads/:id/compact
	c.post("/api/threads/ct-no-such-thread/compact", nil).Want(404)

	// Fewer than two effective messages: nothing to compact.
	empty := str(ctThread(t, c, nil)["id"])
	v := c.post("/api/threads/"+esc(empty)+"/compact", nil).Want(200).Obj()
	assertShape(t, "nothing", v, obj{"success": false, "compactedCount": 0.0, "savedTokens": 0.0, "code": "nothing_to_compact", "error": "string"})

	seed := func(tid string) {
		for i := 0; i < 3; i++ {
			t2Inject(t, c, tid, "user", t2Text("ct compact question "+strings.Repeat("words ", 50)))
			t2Notify(t, c, tid, "ct compact answer "+strings.Repeat("reply ", 50))
		}
	}
	// No thread model and no summary model configured.
	noModel := str(ctThread(t, c, nil)["id"])
	seed(noModel)
	assertShape(t, "no model", c.post("/api/threads/"+esc(noModel)+"/compact", nil).Want(400).Obj(), obj{"success": false, "error": "No model configured for summarization"})
	badModel := str(ctThread(t, c, map[string]any{"model": "ct-no-such-provider:m"})["id"])
	seed(badModel)
	assertShape(t, "unknown provider", c.post("/api/threads/"+esc(badModel)+"/compact", nil).Want(400).Obj(), obj{"success": false, "error": "Summary model provider not found or disabled"})

	// A real compaction through the mock model.
	llm := ctLLM(t)
	_, model := ctProvider(t, c, llm, "custom")
	llm.SetDefault(mockllm.Reply{Text: "ct summary of the conversation"})
	tid := str(ctThread(t, c, map[string]any{"model": model})["id"])
	seed(tid)
	mark := ws.mark()
	v = c.post("/api/threads/"+esc(tid)+"/compact", map[string]any{"model": model}).Want(200).Obj()
	assertShape(t, "compact", v, obj{"success": "bool", "compactedCount": "number", "savedTokens": "number"})
	// route: WS /ws/threads
	ev := ws.waitFor(mark, 5*time.Second, "context_compaction_started", func(m map[string]any) bool {
		return m["type"] == "context_compaction_started" && dig(m, "data", "threadId") == tid
	})
	assertShape(t, "context_compaction_started", ev, obj{"data": obj{"threadId": tid, "messageCount": 6.0}})
	ev = ws.waitFor(mark, 5*time.Second, "context_compacted", func(m map[string]any) bool {
		return m["type"] == "context_compacted" && dig(m, "data", "threadId") == tid
	})
	assertShape(t, "context_compacted", ev, obj{"data": obj{"threadId": tid, "originalTokens": "number", "compactedTokens": "number",
		"compactedMessageCount": "number", "success": "bool"}})
	if v["success"] == true {
		if v["compactedCount"].(float64) <= 0 {
			t.Fatalf("successful compaction with count %v", v["compactedCount"])
		}
		ws.waitFor(mark, 5*time.Second, "context_usage_update", func(m map[string]any) bool {
			return m["type"] == "context_usage_update" && dig(m, "data", "threadId") == tid
		})
		// The summary call reached the mock.
		if len(llm.RequestsOf(mockllm.KindChat)) == 0 {
			t.Fatal("compaction made no model request")
		}
		// Compacted rows are flagged and an indicator row is added.
		msgs := c.get("/api/threads/" + esc(tid) + "/messages").Want(200).Arr()
		compacted, indicator := 0, 0
		for _, m := range msgs {
			if dig(m, "metadata", "isCompacted") == true {
				compacted++
			}
			if dig(m, "metadata", "isCompactionIndicator") == true {
				indicator++
			}
		}
		if compacted == 0 || indicator != 1 {
			t.Fatalf("after compaction: %d compacted rows, %d indicators", compacted, indicator)
		}
	} else {
		t.Logf("compaction declined: %v", v)
		if v["code"] != "nothing_to_compact" {
			t.Fatalf("unsuccessful compaction without nothing_to_compact: %v", v)
		}
	}
}

func TestThreads2ReadOnlyViews(t *testing.T) {
	c := newClient(t)
	tid := str(ctThread(t, c, nil)["id"])
	base := "/api/threads/" + esc(tid)

	// route: GET /api/threads/:threadId/subagent-messages
	if n := len(c.get(base + "/subagent-messages").Want(200).Arr()); n != 0 {
		t.Fatalf("%d subagent messages", n)
	}
	c.get("/api/threads/ct-no-such-thread/subagent-messages").Want(200)
	// route: GET /api/threads/:threadId/subagents/live
	if n := len(c.get(base + "/subagents/live").Want(200).Arr()); n != 0 {
		t.Fatalf("%d live subagents", n)
	}
	// route: GET /api/threads/:threadId/agent-crew
	assertShape(t, "agent-crew", c.get(base+"/agent-crew").Want(200).Obj(), obj{"missions": arr{}})
	if n := len(c.get(base + "/agent-crew").Obj()["missions"].([]any)); n != 0 {
		t.Fatalf("%d missions", n)
	}
	// route: GET /api/threads/:threadId/missions/:missionId/harness
	assertShape(t, "no mission", c.get(base+"/missions/ct-no-such-mission/harness").Want(404).Obj(), obj{"error": "Mission not found"})
	// route: GET /api/threads/:threadId/traces
	assertShape(t, "traces", c.get(base+"/traces").Want(200).Obj(), obj{"traces": arr{}})
	c.get(base + "/traces?limit=5").Want(200)
	// route: GET /api/messages/:messageId/trace
	assertShape(t, "no trace", c.get("/api/messages/ct-no-such-message/trace").Want(404).Obj(), obj{"error": "No trace for message"})
	if r := c.get("/api/messages/ct-no-such-message/trace?format=tree").Want(200); !strings.HasPrefix(r.Header.Get("Content-Type"), "text/plain") {
		t.Fatalf("tree trace Content-Type %q", r.Header.Get("Content-Type"))
	}
}

func TestThreads2ContextUsage(t *testing.T) {
	c := newClient(t)
	llm := ctLLM(t)
	_, model := ctProvider(t, c, llm, "custom")
	tid := str(ctThread(t, c, nil)["id"])
	base := "/api/threads/" + esc(tid) + "/context-usage"

	// route: GET /api/threads/:threadId/context-usage
	assertShape(t, "no model", c.get(base).Want(400).Obj(), obj{"error": "Model parameter is required"})
	c.get("/api/threads/ct-no-such-thread/context-usage?model=" + esc(model)).Want(404)
	// No messages: a fixed zero answer (even for a malformed model).
	assertShape(t, "empty", c.get(base+"?model=nocolon").Want(200).Obj(), obj{"threadId": tid, "usagePercent": 0.0, "totalTokens": 0.0, "contextWindow": 128000.0})

	t2Inject(t, c, tid, "user", t2Text("ct context "+strings.Repeat("token ", 200)))
	c.get(base + "?model=nocolon").Want(400)
	v := c.get(base + "?model=" + esc(model)).Want(200).Obj()
	assertShape(t, "estimated", v, obj{"threadId": tid, "usagePercent": "number", "totalTokens": "number", "contextWindow": "number"})
	if v["totalTokens"].(float64) <= 0 || v["contextWindow"].(float64) <= 0 {
		t.Fatalf("context usage %v", v)
	}
}

func TestThreads2FileWritesAndDiffStats(t *testing.T) {
	c := newClient(t)
	tid := str(ctThread(t, c, nil)["id"])
	base := "/api/threads/" + esc(tid)

	// route: GET /api/threads/:threadId/file-writes
	assertShape(t, "none", c.get(base+"/file-writes").Want(200).Obj(), obj{"fileWrites": arr{}})
	// route: GET /api/threads/:threadId/diff-stats
	assertShape(t, "none", c.get(base+"/diff-stats").Want(200).Obj(), obj{"additions": 0.0, "deletions": 0.0, "filesChanged": 0.0})
	assertShape(t, "unknown thread", c.get("/api/threads/ct-no-such-thread/diff-stats").Want(200).Obj(), obj{"additions": 0.0, "deletions": 0.0, "filesChanged": 0.0})
	// The cache is keyed on the thread's millisecond updated_at: an inject
	// landing in the same millisecond as the thread's creation (Go's is fast
	// enough) would leave the "none" row looking fresh, in Node as in Go.
	time.Sleep(3 * time.Millisecond)

	mid := t2Inject(t, c, tid, "assistant",
		map[string]any{"type": "tool-Write", "toolCallId": "ct-w1", "state": "output-available",
			"input": map[string]any{"file_path": "/tmp/ct/a.txt", "content": "one\ntwo\nthree"}, "output": map[string]any{"bytes_written": 13}},
		map[string]any{"type": "tool-Edit", "toolCallId": "ct-e1", "state": "output-available",
			"input": map[string]any{"file_path": "/tmp/ct/a.txt", "old_string": "two", "new_string": "2\n2b"}, "output": "ok"},
		map[string]any{"type": "tool-Write", "toolCallId": "ct-w2", "state": "output-available",
			"input": map[string]any{"file_path": "/tmp/ct/a.txt", "content": "fresh"}},
		// Still streaming its input: not a change yet.
		map[string]any{"type": "tool-Write", "toolCallId": "ct-w3", "state": "input-streaming",
			"input": map[string]any{"file_path": "/tmp/ct/b.txt", "content": "partial"}},
	)
	fw := c.get(base + "/file-writes").Want(200).Obj()["fileWrites"].([]any)
	if len(fw) != 3 {
		t.Fatalf("file-writes: %v", fw)
	}
	assertShape(t, "write", fw[0], obj{"type": "write", "filePath": "/tmp/ct/a.txt", "content": "one\ntwo\nthree", "bytesWritten": 13.0,
		"toolCallId": "ct-w1", "messageId": mid, "timestamp": "string"})
	assertShape(t, "edit", fw[1], obj{"type": "edit", "filePath": "/tmp/ct/a.txt", "oldString": "two", "newString": "2\n2b", "replaceAll": false,
		"toolCallId": "ct-e1", "messageId": mid, "timestamp": "string"})
	// A re-Write carries the tracked (post-edit) content as previousContent.
	assertShape(t, "rewrite", fw[2], obj{"type": "write", "content": "fresh", "previousContent": "one\n2\n2b\nthree", "bytesWritten": 5.0, "toolCallId": "ct-w2"})

	// The file the thread wrote whole counts once, by its final content
	// ("fresh"): the first Write and its Edit are not added on top.
	ds := c.get(base + "/diff-stats").Want(200).Obj()
	assertShape(t, "diff-stats", ds, obj{"additions": 1.0, "deletions": 0.0, "filesChanged": 1.0})
	// Cached until the thread changes; a second read agrees.
	if ds2 := c.get(base + "/diff-stats").Want(200).Obj(); ds2["additions"] != ds["additions"] || ds2["deletions"] != ds["deletions"] {
		t.Fatalf("diff-stats changed between reads: %v vs %v", ds, ds2)
	}
}

func TestThreads2ACPCommands(t *testing.T) {
	c := newClient(t)
	llm := ctLLM(t)
	p, _ := ctProvider(t, c, llm, "custom")
	tid := str(ctThread(t, c, nil)["id"])
	// route: GET /api/threads/:threadId/providers/:providerId/acp-commands
	c.get("/api/threads/" + esc(tid) + "/providers/ct-no-such-provider/acp-commands").Want(404)
	assertShape(t, "not acp", c.get("/api/threads/"+esc(tid)+"/providers/"+esc(str(p["id"]))+"/acp-commands").Want(400).Obj(),
		obj{"error": "Provider is not an ACP provider"})

	// An ACP provider without a command, and one (gemini) that has no slash commands.
	noCmd := uniq("ct-acp")
	c.post("/api/providers", map[string]any{"id": noCmd, "name": "CT acp", "type": "acp", "enabled": true}).Want(201)
	t.Cleanup(func() { c.del("/api/providers/" + esc(noCmd)) })
	assertShape(t, "no command", c.get("/api/threads/"+esc(tid)+"/providers/"+esc(noCmd)+"/acp-commands").Want(400).Obj(),
		obj{"error": "ACP command is not configured"})
	gem := uniq("ct-acp")
	c.post("/api/providers", map[string]any{"id": gem, "name": "CT gemini", "type": "acp", "acpCommand": "gemini", "enabled": true}).Want(201)
	t.Cleanup(func() { c.del("/api/providers/" + esc(gem)) })
	assertShape(t, "gemini", c.get("/api/threads/"+esc(tid)+"/providers/"+esc(gem)+"/acp-commands").Want(200).Obj(),
		obj{"commands": arr{}, "threadId": tid, "providerId": gem})
}
