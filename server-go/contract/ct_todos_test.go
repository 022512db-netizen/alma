//go:build contract

package contract

import (
	"testing"
	"time"
)

func TestTodosWriteBroadcast(t *testing.T) {
	c := newClient(t)
	ws := wsDial(t, "/ws/threads")
	tid := uniq("ct-todo-thread")

	// route: POST /api/todos
	c.post("/api/todos", map[string]any{}).Want(400)
	v := c.post("/api/todos", map[string]any{"todos": "nope"}).Want(400).Obj()
	assertShape(t, "bad todos", v, obj{"error": "string"})

	// route: WS /ws/threads
	mark := ws.mark()
	todos := []any{
		map[string]any{"content": "write tests", "activeForm": "Writing tests", "status": "in_progress", "extra": "dropped"},
		map[string]any{"content": "ship", "status": "pending"},
	}
	w := c.post("/api/todos", map[string]any{"todos": todos, "threadId": tid}).Want(200).Obj()
	todoShape := obj{"content": "string", "status": "string", "updatedAt": "string"}
	assertShape(t, "write todos", w, obj{"count": 2.0, "savedAt": "string", "todos": arr{todoShape}})
	if dig(w, "todos", 0, "activeForm") != "Writing tests" || dig(w, "todos", 0, "status") != "in_progress" ||
		dig(w, "todos", 1, "content") != "ship" || dig(w, "todos", 0, "extra") != nil || w["savedAt"] != dig(w, "todos", 0, "updatedAt") {
		t.Fatalf("stored todos: %v", w)
	}
	ev := ws.waitFor(mark, 5*time.Second, "todo_update", func(m map[string]any) bool {
		return m["type"] == "todo_update" && dig(m, "data", "threadId") == tid
	})
	assertShape(t, "todo_update", ev, obj{"type": "todo_update", "timestamp": "string", "data": obj{"threadId": tid, "todos": arr{todoShape}}})
	if n := len(dig(ev, "data", "todos").([]any)); n != 2 {
		t.Fatalf("todo_update carries %d todos", n)
	}

	// An empty list clears; savedAt falls back to now.
	mark = ws.mark()
	e := c.post("/api/todos", map[string]any{"todos": []any{}, "threadId": tid}).Want(200).Obj()
	assertShape(t, "clear todos", e, obj{"count": 0.0, "todos": arr{}, "savedAt": "string"})
	ws.waitFor(mark, 5*time.Second, "todo_update (cleared)", func(m map[string]any) bool {
		return m["type"] == "todo_update" && dig(m, "data", "threadId") == tid && len(dig(m, "data", "todos").([]any)) == 0
	})

	// Without a threadId the update is broadcast with threadId null.
	mark = ws.mark()
	c.post("/api/todos", map[string]any{"todos": []any{map[string]any{"content": "ct-orphan", "status": "pending"}}}).Want(200)
	ws.waitFor(mark, 5*time.Second, "todo_update (no thread)", func(m map[string]any) bool {
		return m["type"] == "todo_update" && dig(m, "data", "threadId") == nil && dig(m, "data", "todos", 0, "content") == "ct-orphan"
	})
}

func TestTodosGet(t *testing.T) {
	c := newClient(t)
	tid := uniq("ct-todo-thread")
	c.post("/api/todos", map[string]any{"todos": []any{map[string]any{"content": "x", "status": "pending"}}, "threadId": tid}).Want(200)
	// route: GET /api/todos
	v := c.get("/api/todos").Want(200).Obj()
	// Without a thread, an HTTP request has no tool-call context: always
	// an empty list.
	assertShape(t, "todos", v, obj{"todos": arr{}})
	if n := len(v["todos"].([]any)); n != 0 {
		t.Fatalf("GET /api/todos returned %d todos", n)
	}
	// ?threadId= reads that thread's list.
	v = c.get("/api/todos?threadId=" + esc(tid)).Want(200).Obj()
	assertShape(t, "thread todos", v, obj{"todos": arr{obj{"content": "x", "status": "pending"}}})
	if n := len(v["todos"].([]any)); n != 1 {
		t.Fatalf("GET /api/todos?threadId= returned %d todos", n)
	}
	for _, q := range []string{"?threadId=" + uniq("ct-none"), "?threadId="} {
		if n := len(c.get("/api/todos" + q).Want(200).Obj()["todos"].([]any)); n != 0 {
			t.Fatalf("GET /api/todos%s returned %d todos", q, n)
		}
	}
}
