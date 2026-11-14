//go:build contract

package contract

import (
	"testing"
	"time"
)

// Reads the Go server serves for the memories group: paging, the thread
// filter, stats per source/thread, and the in-memory routes Express
// registers before /api/memories/:id (a case-insensitive match must still
// reach them, never the :id handler).

func TestMemoriesReadsPagingAndRouting(t *testing.T) {
	c := newClient(t)
	ctMemoryEmbedder(t, c)

	// route: GET /api/memories/status
	assertShape(t, "STATUS", c.get("/api/memories/STATUS").Want(200).Obj(),
		obj{"ready": true, "initialized": true, "error": "null", "rebuilding": "bool"})
	// route: GET /api/memories/rebuild-progress
	assertShape(t, "Rebuild-Progress", c.get("/api/memories/Rebuild-Progress/").Want(200).Obj(),
		obj{"status": "string", "total": "number", "current": "number"})

	th := str(ctThread(t, c, nil)["id"])
	before := c.get("/api/memories/stats").Want(200).Obj()
	manual0, _ := dig(before, "bySource", "manual").(float64)

	a := ctMemory(t, c, map[string]any{"content": uniq("ct page a"), "threadId": th})
	time.Sleep(5 * time.Millisecond) // distinct updatedAt: the order is by it
	b := ctMemory(t, c, map[string]any{"content": uniq("ct page b"), "threadId": th})
	ctMemory(t, c, map[string]any{"content": uniq("ct page other")})

	// route: GET /api/memories
	// Newest update first; the total counts the thread's memories only.
	p := c.get("/api/memories?threadId=" + esc(th) + "&limit=1&offset=1").Want(200).Obj()
	assertShape(t, "page", p, obj{"items": arr{memoryShape}, "total": 2.0, "limit": 1.0, "offset": 1.0})
	if len(p["items"].([]any)) != 1 || str(dig(p, "items", 0, "id")) != str(a["id"]) {
		t.Fatalf("second page of the thread: %v, want %s", p["items"], a["id"])
	}
	p = c.get("/api/memories?threadId=" + esc(th) + "&limit=0").Want(200).Obj()
	assertShape(t, "limit=0", p, obj{"items": "array", "total": 2.0, "limit": 20.0, "offset": 0.0})
	if str(dig(p, "items", 0, "id")) != str(b["id"]) {
		t.Fatalf("first item %v, want the newest %s", dig(p, "items", 0, "id"), b["id"])
	}
	if n := len(c.get("/api/memories?threadId=" + esc(th) + "&limit=").Want(200).Arr()); n != 2 {
		t.Fatalf("empty limit is the flat list: %d items", n)
	}
	assertShape(t, "trailing slash", c.get("/api/memories/"+esc(str(a["id"]))+"/").Want(200).Obj(), memoryShape)

	// route: GET /api/memories/stats
	st := c.get("/api/memories/stats").Want(200).Obj()
	if n, _ := dig(st, "bySource", "manual").(float64); n != manual0+3 {
		t.Fatalf("bySource.manual %v, want %v", n, manual0+3)
	}
	if dig(st, "byThread", th) != 2.0 {
		t.Fatalf("byThread[%s] = %v", th, dig(st, "byThread", th))
	}

	// route: GET /api/memories/sleep/runs
	runs := c.get("/api/memories/sleep/runs?limit=1").Want(200).Obj()
	assertShape(t, "runs limit=1", runs, obj{"runs": "array"})
	if n := len(runs["runs"].([]any)); n > 1 {
		t.Fatalf("limit=1 gave %d runs", n)
	}
	// route: GET /api/memories/archive
	ar := c.get("/api/memories/archive?limit=1&offset=0").Want(200).Obj()
	if n := len(ar["items"].([]any)); n > 1 {
		t.Fatalf("archive limit=1 gave %d items", n)
	}
}
