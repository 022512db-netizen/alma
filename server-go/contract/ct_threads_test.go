//go:build contract

package contract

import (
	"testing"
	"time"
)

var threadShape = obj{
	"id": "string", "title": "string", "model": "string|null", "workspaceId": "string|null",
	"isGenerating": "bool", "isFavorited": "bool", "isIncognito": "bool", "enableArtifacts": "bool",
	"reasoningEffort": "string|null", "metadata": "object|null", "createdAt": "string", "updatedAt": "string",
}

// threadEvent matches a /ws/threads message of type typ about thread id
// (data.id or data.threadId).
func threadEvent(typ, id string) func(map[string]any) bool {
	return func(m map[string]any) bool {
		return m["type"] == typ && (dig(m, "data", "id") == id || dig(m, "data", "threadId") == id)
	}
}

func TestThreadsWSSnapshotOnConnect(t *testing.T) {
	// route: WS /ws/threads
	ws := wsDial(t, "/ws/threads")
	m := ws.waitFor(0, 5*time.Second, "generating_snapshot", isType("generating_snapshot"))
	assertShape(t, "generating_snapshot", m, obj{"type": "string", "data": obj{"ids": "array"}})
}

func TestThreadsCRUD(t *testing.T) {
	c := newClient(t)
	ws := wsDial(t, "/ws/threads")
	mark := ws.mark()

	// route: POST /api/threads
	th := ctThread(t, c, map[string]any{"model": "ct-none:m", "reasoningEffort": "high"})
	assertShape(t, "created thread", th, threadShape)
	id := str(th["id"])
	if th["model"] != "ct-none:m" || th["reasoningEffort"] != "high" || th["isGenerating"] != false {
		t.Fatalf("created thread fields: %v", th)
	}
	// route: WS /ws/threads
	ev := ws.waitFor(mark, 5*time.Second, "thread_created", threadEvent("thread_created", id))
	assertShape(t, "thread_created", ev, obj{"type": "string", "timestamp": "string", "data": threadShape})

	v := c.post("/api/threads", map[string]any{"model": "x"}).Want(400).Obj()
	assertShape(t, "no title", v, obj{"error": "string"})

	// route: GET /api/threads/:id
	got := c.get("/api/threads/" + esc(id)).Want(200).Obj()
	assertShape(t, "GET thread", got, obj{"id": id, "title": th["title"], "messages": arr{}})
	c.get("/api/threads/ct-no-such-thread").Want(404)

	// route: GET /api/threads
	list := c.get("/api/threads").Want(200).Arr()
	if !containsID(list, id) {
		t.Fatalf("GET /api/threads lacks %s", id)
	}
	byIDs := c.get("/api/threads?ids=" + esc(id)).Want(200).Arr()
	if len(byIDs) != 1 || !containsID(byIDs, id) {
		t.Fatalf("GET /api/threads?ids= returned %d rows", len(byIDs))
	}
	lite := c.get("/api/threads?fields=list").Want(200).Arr()
	if !containsID(lite, id) {
		t.Fatalf("GET /api/threads?fields=list lacks %s", id)
	}

	// route: PUT /api/threads/:id
	mark = ws.mark()
	up := c.put("/api/threads/"+esc(id), map[string]any{"title": "CT renamed", "isFavorited": true}).Want(200).Obj()
	if up["title"] != "CT renamed" || up["isFavorited"] != true {
		t.Fatalf("PUT thread: %v", up)
	}
	ws.waitFor(mark, 5*time.Second, "thread_updated", func(m map[string]any) bool {
		return threadEvent("thread_updated", id)(m) && dig(m, "data", "title") == "CT renamed"
	})
	c.put("/api/threads/ct-no-such-thread", map[string]any{"title": "x"}).Want(404)

	// route: GET /api/threads/:threadId/messages
	msgs := c.get("/api/threads/" + esc(id) + "/messages").Want(200).Arr()
	if len(msgs) != 0 {
		t.Fatalf("new thread has %d messages", len(msgs))
	}
	page := c.get("/api/threads/" + esc(id) + "/messages?page=1&limit=10").Want(200).Obj()
	assertShape(t, "message page", page, obj{"offset": 0.0, "limit": 10.0, "hasMore": false, "nextOffset": "null"})
	c.get("/api/threads/" + esc(id) + "/messages?page=1&limit=0").Want(400)
	c.get("/api/threads/ct-no-such-thread/messages?page=1").Want(404)

	// route: DELETE /api/threads/:id
	mark = ws.mark()
	c.del("/api/threads/" + esc(id)).Want(204)
	ws.waitFor(mark, 5*time.Second, "thread_deleted", threadEvent("thread_deleted", id))
	c.get("/api/threads/" + esc(id)).Want(404)
	c.del("/api/threads/" + esc(id)).Want(404)
}

func containsID(list []any, id string) bool {
	for _, x := range list {
		if m, _ := x.(map[string]any); str(m["id"]) == id {
			return true
		}
	}
	return false
}
