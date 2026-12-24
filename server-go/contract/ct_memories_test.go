//go:build contract

package contract

import (
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// ctMemoryEmbedder creates a custom provider on a mock LLM and selects it as
// the memory embedding model for the rest of the test. Memories the test
// creates through ctMemory are deleted when it ends.
func ctMemoryEmbedder(t *testing.T, c *ctClient) (*mockllm.Server, string) {
	t.Helper()
	llm := ctLLM(t)
	_, model := ctProvider(t, c, llm, "custom")
	ctPatchSettingsUndo(t, c, map[string]any{"memory": map[string]any{"embeddingModel": model}})
	return llm, model
}

func ctMemory(t *testing.T, c *ctClient, body map[string]any) map[string]any {
	t.Helper()
	m := c.post("/api/memories", body).Want(201).Obj()
	id := str(m["id"])
	if id == "" {
		t.Fatalf("POST /api/memories: no id in %v", m)
	}
	t.Cleanup(func() { c.del("/api/memories/" + esc(id)) })
	return m
}

var memoryShape = obj{
	"id": "string", "content": "string", "metadata": "object",
	"threadId": "string|null", "messageId": "string|null", "userId": "string|null",
	"createdAt": "string", "updatedAt": "string",
}

func idsOf(items []any) map[string]bool {
	out := map[string]bool{}
	for _, it := range items {
		if m, ok := it.(map[string]any); ok {
			out[str(m["id"])] = true
		}
	}
	return out
}

func TestMemoriesStatusAndEmptyReads(t *testing.T) {
	c := newClient(t)
	// route: GET /api/memories/status
	st := c.get("/api/memories/status").Want(200).Obj()
	assertShape(t, "memory status", st, obj{"ready": true, "initialized": true, "error": "null", "rebuilding": "bool"})

	// route: GET /api/memories/stats
	assertShape(t, "memory stats", c.get("/api/memories/stats").Want(200).Obj(),
		obj{"total": "number", "bySource": "object", "byThread": "object"})

	// route: GET /api/memories/embedding-model
	assertShape(t, "embedding-model", c.get("/api/memories/embedding-model").Want(200).Obj(), obj{"model": "string|null"})

	// route: GET /api/memories/rebuild-progress
	assertShape(t, "rebuild-progress", c.get("/api/memories/rebuild-progress").Want(200).Obj(),
		obj{"status": "string", "total": "number", "current": "number"})

	// route: GET /api/memories/:id
	r := c.get("/api/memories/" + uniq("ct-missing")).Want(404)
	errContains(t, r, "Memory not found")

	// route: GET /api/memories/archive
	// Registered before /api/memories/:id, so "archive" is not a memory id.
	for _, q := range []string{"", "?limit=5&offset=0", "?runId=" + uniq("ct-run")} {
		assertShape(t, "archive"+q, c.get("/api/memories/archive"+q).Want(200).Obj(), obj{"items": "array", "total": "number"})
	}
	if n := len(c.get("/api/memories/archive?runId=" + uniq("ct-run")).Want(200).Obj()["items"].([]any)); n != 0 {
		t.Errorf("archive of an unknown run has %d items", n)
	}
}

func TestMemoriesValidationWithoutEmbedder(t *testing.T) {
	c := newClient(t)
	// No provider and no memory.embeddingModel: nothing can embed.
	// route: POST /api/memories
	errContains(t, c.post("/api/memories", map[string]any{}).Want(400), "Content is required")
	errContains(t, c.post("/api/memories", map[string]any{"content": "   "}).Want(400), "Content is required")
	// Node refuses to store a memory it can't embed; Go keeps its text and
	// finds it by words (TestMemoryWithoutAnEmbedder).
	create := func(content string) {
		t.Helper()
		if ctServer() == "node" {
			errContains(t, c.post("/api/memories", map[string]any{"content": content}).Want(400), "No embedding provider configured")
			return
		}
		m := c.post("/api/memories", map[string]any{"content": content}).Want(201).Obj()
		if m["content"] != content {
			t.Fatalf("stored %v", m)
		}
		c.del("/api/memories/" + str(m["id"])).Want(204)
	}
	create("ct no embedder")

	// route: POST /api/memories/search
	errContains(t, c.post("/api/memories/search", map[string]any{}).Want(400), "Query is required")
	errContains(t, c.post("/api/memories/search", map[string]any{"query": "x", "rewriteQuery": false}).Want(400), "No embedding provider configured")

	// route: POST /api/memories/rebuild
	r := c.post("/api/memories/rebuild", map[string]any{}).Want(400)
	assertShape(t, "rebuild without provider", r.Obj(), obj{"error": "No embedding provider available", "details": "string"})

	// route: POST /api/memories/archive/:id/restore
	errContains(t, c.post("/api/memories/archive/"+uniq("ct")+"/restore", map[string]any{}).Want(400),
		"No embedding provider configured. Restore needs to recompute the embedding.")

	// A custom provider alone is not used for embeddings until a model is named.
	llm := ctLLM(t)
	ctProvider(t, c, llm, "custom")
	create("ct custom unnamed")
	if n := len(llm.RequestsOf(mockllm.KindEmbeddings)); n != 0 {
		t.Fatalf("custom provider without embeddingModel was asked for %d embeddings", n)
	}
}

func TestMemoriesCRUD(t *testing.T) {
	c := newClient(t)
	llm, _ := ctMemoryEmbedder(t, c)
	th := ctThread(t, c, nil)
	thID := str(th["id"])
	content := uniq("ct memory: the user likes green tea")

	// route: POST /api/memories
	m := ctMemory(t, c, map[string]any{
		"content": "  " + content + "  ", "threadId": thID,
		"metadata": map[string]any{"tags": []any{"ct"}, "importance": 0.9},
	})
	assertShape(t, "created memory", m, memoryShape)
	if m["content"] != content || m["threadId"] != thID {
		t.Fatalf("created memory: content %q threadId %v", m["content"], m["threadId"])
	}
	assertShape(t, "created memory metadata", m["metadata"], obj{"source": "manual", "tags": arr{"string"}, "importance": "number"})
	if dig(m, "metadata", "importance") != 0.9 || dig(m, "metadata", "tags", 0) != "ct" {
		t.Fatalf("metadata not kept: %v", m["metadata"])
	}
	if _, ok := llm.WaitFor(5*time.Second, func(r *mockllm.Request) bool {
		return r.Kind == mockllm.KindEmbeddings && strings.Contains(string(r.Body), content)
	}); !ok {
		t.Fatalf("no embeddings request for the memory content")
	}
	id := str(m["id"])

	// route: GET /api/memories/:id
	got := c.get("/api/memories/" + esc(id)).Want(200).Obj()
	assertShape(t, "memory", got, memoryShape)
	if got["content"] != content {
		t.Fatalf("GET memory content %q", got["content"])
	}

	// route: GET /api/memories
	if !idsOf(c.get("/api/memories").Want(200).Arr())[id] {
		t.Fatalf("GET /api/memories lacks %s", id)
	}
	page := c.get("/api/memories?limit=1000&offset=0").Want(200).Obj()
	assertShape(t, "paged memories", page, obj{"items": arr{memoryShape}, "total": "number", "limit": 1000.0, "offset": 0.0})
	if !idsOf(page["items"].([]any))[id] {
		t.Fatalf("paged list lacks %s", id)
	}
	def := c.get("/api/memories?offset=0").Want(200).Obj()
	if def["limit"] != 20.0 {
		t.Fatalf("default page limit %v, want 20", def["limit"])
	}
	byThread := c.get("/api/memories?threadId=" + esc(thID)).Want(200).Arr()
	if len(byThread) != 1 || str(dig(byThread, 0, "id")) != id {
		t.Fatalf("threadId filter: %v", byThread)
	}

	// route: GET /api/memories/stats
	stats := c.get("/api/memories/stats").Want(200).Obj()
	if n, _ := stats["total"].(float64); n < 1 {
		t.Fatalf("stats total %v", stats["total"])
	}
	if n, _ := dig(stats, "byThread", thID).(float64); n != 1 {
		t.Fatalf("stats byThread[%s] = %v", thID, dig(stats, "byThread", thID))
	}

	// route: POST /api/memories/search
	sr := c.post("/api/memories/search", map[string]any{"query": content, "rewriteQuery": false, "threshold": 0.0, "limit": 50}).Want(200).Obj()
	assertShape(t, "search", sr, obj{"results": "array", "originalQuery": content})
	found := false
	for _, x := range sr["results"].([]any) {
		if str(dig(x, "id")) == id {
			found = true
			if _, ok := dig(x, "score").(float64); !ok {
				t.Fatalf("search result without score: %v", x)
			}
		}
	}
	if !found {
		t.Fatalf("search for the exact content did not return %s: %v", id, sr["results"])
	}
	if n := len(llm.RequestsOf(mockllm.KindChat, mockllm.KindResponses)); n != 0 {
		t.Fatalf("rewriteQuery:false still called the LLM %d times", n)
	}

	// route: PUT /api/memories/:id
	newContent := content + " (updated)"
	mark := len(llm.RequestsOf(mockllm.KindEmbeddings))
	up := c.put("/api/memories/"+esc(id), map[string]any{"content": newContent}).Want(200).Obj()
	if up["content"] != newContent {
		t.Fatalf("PUT memory content %q", up["content"])
	}
	if len(llm.RequestsOf(mockllm.KindEmbeddings)) <= mark {
		t.Fatalf("PUT with new content did not re-embed")
	}
	if c.get("/api/memories/" + esc(id)).Want(200).Obj()["content"] != newContent {
		t.Fatalf("GET after PUT shows old content")
	}
	errContains(t, c.put("/api/memories/"+uniq("ct-missing"), map[string]any{"content": "x"}).Want(404), "Memory not found")

	// route: DELETE /api/memories/:id
	c.del("/api/memories/" + esc(id)).Want(204)
	c.get("/api/memories/" + esc(id)).Want(404)
	errContains(t, c.del("/api/memories/"+esc(id)).Want(404), "Memory not found")
}

func TestMemoriesDeleteByThread(t *testing.T) {
	c := newClient(t)
	ctMemoryEmbedder(t, c)
	a := str(ctThread(t, c, nil)["id"])
	b := str(ctThread(t, c, nil)["id"])
	ctMemory(t, c, map[string]any{"content": uniq("ct a1"), "threadId": a})
	ctMemory(t, c, map[string]any{"content": uniq("ct a2"), "threadId": a})
	keep := ctMemory(t, c, map[string]any{"content": uniq("ct b1"), "threadId": b})

	// route: DELETE /api/memories
	r := c.del("/api/memories?threadId=" + esc(a)).Want(200).Obj()
	if r["deleted"] != 2.0 {
		t.Fatalf("DELETE by thread: %v, want deleted 2", r)
	}
	if n := len(c.get("/api/memories?threadId=" + esc(a)).Want(200).Arr()); n != 0 {
		t.Fatalf("%d memories left on the cleared thread", n)
	}
	c.get("/api/memories/" + esc(str(keep["id"]))).Want(200)
}

func TestMemoriesUnknownThread(t *testing.T) {
	c := newClient(t)
	ctMemoryEmbedder(t, c)
	// route: POST /api/memories
	// A threadId that names no thread fails the foreign key; the memory is
	// stored without one.
	m := ctMemory(t, c, map[string]any{"content": uniq("ct orphan"), "threadId": uniq("ct-no-thread")})
	if m["threadId"] != nil {
		t.Fatalf("threadId %v, want null", m["threadId"])
	}
}

func TestMemoriesEmbeddingFailure(t *testing.T) {
	c := newClient(t)
	id := uniq("ct-custom-dead")
	c.post("/api/providers", map[string]any{
		"id": id, "name": "CT dead", "type": "custom", "apiKey": "ct-key", "apiFormat": "openai-chat",
		"baseURL": ctLoopbackURL(ctClosedPort(t)) + "/v1", "enabled": true, "models": []string{"mock-dead"},
	}).Want(201)
	t.Cleanup(func() { c.del("/api/providers/" + esc(id)) })
	ctPatchSettingsUndo(t, c, map[string]any{
		"memory":  map[string]any{"embeddingModel": id + ":mock-dead"},
		"network": map[string]any{"retryAttempts": 0.0},
	})
	// route: POST /api/memories
	r := c.post("/api/memories", map[string]any{"content": uniq("ct unreachable")}).Want(500)
	assertShape(t, "embedding failure", r.Obj(), obj{"error": "Failed to create memory", "details": "string"})
}

func TestMemoriesRebuild(t *testing.T) {
	c := newClient(t)
	llm, model := ctMemoryEmbedder(t, c)
	ws := wsDial(t, "/ws/memory")
	ctMemory(t, c, map[string]any{"content": uniq("ct rebuild one")})
	ctMemory(t, c, map[string]any{"content": uniq("ct rebuild two")})

	mark := ws.mark()
	before := len(llm.RequestsOf(mockllm.KindEmbeddings))
	// route: POST /api/memories/rebuild
	r := c.post("/api/memories/rebuild", map[string]any{}).Want(200).Obj()
	assertShape(t, "rebuild", r, obj{"success": true, "message": "Embedding rebuild completed"})
	if len(llm.RequestsOf(mockllm.KindEmbeddings)) <= before {
		t.Fatalf("rebuild did not re-embed")
	}
	// route: WS /ws/memory
	ev := ws.waitFor(mark, 5*time.Second, "memory-rebuild-progress", isType("memory-rebuild-progress"))
	assertShape(t, "memory-rebuild-progress", ev, obj{
		"type": "memory-rebuild-progress", "timestamp": "string",
		"data": obj{"status": "string", "total": "number", "current": "number"},
	})

	// route: GET /api/memories/rebuild-progress
	p := c.get("/api/memories/rebuild-progress").Want(200).Obj()
	assertShape(t, "rebuild-progress after", p, obj{"status": "string", "total": "number", "current": "number"})

	// route: GET /api/memories/embedding-model
	stored := str(c.get("/api/memories/embedding-model").Want(200).Obj()["model"])
	if !strings.Contains(stored, "mock-custom") {
		t.Fatalf("stored embedding model %q after rebuild with %s", stored, model)
	}

	// route: GET /api/memories/status
	if c.get("/api/memories/status").Want(200).Obj()["rebuilding"] != false {
		t.Fatalf("still rebuilding after the rebuild answered")
	}

	// route: POST /api/memories/cancel-rebuild
	assertShape(t, "cancel-rebuild", c.post("/api/memories/cancel-rebuild", map[string]any{}).Want(200).Obj(),
		obj{"success": true, "message": "Rebuild cancelled"})
}

func TestMemoriesSleepCycle(t *testing.T) {
	c := newClient(t)
	ctMemoryEmbedder(t, c)
	// Only Layer 1 (exact duplicates): no LLM, no similarity merges.
	ctPatchSettingsUndo(t, c, map[string]any{"memory": map[string]any{"sleep": map[string]any{
		"llmEnabled": false, "similarityMergeThreshold": 1.5, "llmMergeLow": 1.5,
	}}})
	ws := wsDial(t, "/ws/memory")

	// route: GET /api/memories/sleep/status
	st := c.get("/api/memories/sleep/status").Want(200).Obj()
	assertShape(t, "sleep status", st, obj{
		"sleeping": false, "currentRunId": "null", "lastRun": "object|null", "nextRunDate": "string",
		"settings": obj{
			"enabled": "bool", "dailyTime": "string", "temporaryTtlDays": "number", "archiveRetentionDays": "number",
			"similarityMergeThreshold": 1.5, "llmMergeLow": 1.5, "llmEnabled": false, "llmBatchSize": "number",
			"dedupAcrossUserIds": "bool",
		},
		"archiveCount": "number",
	})
	archived0 := st["archiveCount"].(float64)

	dup := uniq("ct sleep duplicate")
	m1 := ctMemory(t, c, map[string]any{"content": dup})
	m2 := ctMemory(t, c, map[string]any{"content": dup})

	// route: POST /api/memories/sleep/preview
	pv := c.post("/api/memories/sleep/preview", map[string]any{}).Want(200).Obj()
	assertShape(t, "sleep preview", pv, obj{"success": true, "report": obj{
		"archiveProposed": "array", "synthesisProposed": "array", "examined": "number",
		"inputTokens": "number", "outputTokens": "number",
	}})
	// A preview changes nothing.
	c.get("/api/memories/" + esc(str(m1["id"]))).Want(200)
	c.get("/api/memories/" + esc(str(m2["id"]))).Want(200)

	mark := ws.mark()
	// route: POST /api/memories/sleep/run
	run := c.post("/api/memories/sleep/run", map[string]any{}).Want(200).Obj()
	assertShape(t, "sleep run", run, obj{"success": true, "run": obj{
		"id": "string", "startedAt": "string", "endedAt": "string", "status": "completed", "trigger": "manual",
		"examined": "number", "archivedExact": 1.0, "archivedExpired": "number", "archivedOrphan": "number",
		"archivedSimilarity": 0.0, "archivedLlm": 0.0, "inputTokens": "number", "outputTokens": "number", "error": "null",
	}})
	runID := str(dig(run, "run", "id"))
	// route: WS /ws/memory
	started := ws.waitFor(mark, 5*time.Second, "memory-sleep-started", isType("memory-sleep-started"))
	assertShape(t, "memory-sleep-started", started, obj{"data": obj{"runId": runID, "trigger": "manual"}, "timestamp": "string"})
	done := ws.waitFor(mark, 5*time.Second, "memory-sleep-completed", isType("memory-sleep-completed"))
	assertShape(t, "memory-sleep-completed", done, obj{"data": obj{"runId": runID, "status": "completed", "archivedExact": 1.0}})

	// Exactly one of the two identical memories survives.
	live := 0
	for _, m := range []map[string]any{m1, m2} {
		if c.get("/api/memories/"+esc(str(m["id"]))).Status == 200 {
			live++
		}
	}
	if live != 1 {
		t.Fatalf("%d of the duplicate memories survived the sleep run, want 1", live)
	}

	// route: GET /api/memories/sleep/runs
	runs := c.get("/api/memories/sleep/runs").Want(200).Obj()
	assertShape(t, "sleep runs", runs, obj{"runs": arr{obj{"id": "string", "status": "string", "trigger": "string"}}})
	if str(dig(runs, "runs", 0, "id")) != runID {
		t.Fatalf("latest sleep run %v, want %s", dig(runs, "runs", 0, "id"), runID)
	}

	st = c.get("/api/memories/sleep/status").Want(200).Obj()
	if st["archiveCount"].(float64) != archived0+1 || str(dig(st, "lastRun", "id")) != runID {
		t.Fatalf("sleep status after run: archiveCount %v (before %v), lastRun %v", st["archiveCount"], archived0, dig(st, "lastRun", "id"))
	}

	// route: POST /api/memories/sleep/cancel
	assertShape(t, "sleep cancel (idle)", c.post("/api/memories/sleep/cancel", map[string]any{}).Want(200).Obj(), obj{"success": true})

	// route: GET /api/memories/archive
	ar := c.get("/api/memories/archive?runId=" + esc(runID)).Want(200).Obj()
	assertShape(t, "archive of the run", ar, obj{"items": arr{obj{"id": "string", "content": dup, "archivedBy": runID, "archivedReason": "string", "archivedAt": "string"}}, "total": "number"})
	if n := len(ar["items"].([]any)); n != 1 {
		t.Fatalf("archive of the run has %d items, want 1", n)
	}

	// route: POST /api/memories/archive/:id/restore
	errContains(t, c.post("/api/memories/archive/"+uniq("ct-no-archive")+"/restore", map[string]any{}).Want(404), "Archive entry not found")
	aid := str(dig(ar, "items", 0, "id"))
	rs := c.post("/api/memories/archive/"+esc(aid)+"/restore", map[string]any{}).Want(200).Obj()
	assertShape(t, "restore", rs, obj{"success": true, "memory": obj{"id": "string", "content": dup}, "mergedTarget": nil})
	restoredID := str(dig(rs, "memory", "id"))
	t.Cleanup(func() { c.del("/api/memories/" + esc(restoredID)) })
	c.get("/api/memories/" + esc(restoredID)).Want(200)
	if n := len(c.get("/api/memories/archive?runId=" + esc(runID)).Want(200).Obj()["items"].([]any)); n != 0 {
		t.Fatalf("restored entry still archived (%d items)", n)
	}
}

func TestMemoriesClearAll(t *testing.T) {
	c := newClient(t)
	ctMemoryEmbedder(t, c)
	ctMemory(t, c, map[string]any{"content": uniq("ct clear me")})
	// route: DELETE /api/memories
	r := c.del("/api/memories").Want(200).Obj()
	assertShape(t, "clear all", r, obj{"message": "All memories cleared"})
	if n := len(c.get("/api/memories").Want(200).Arr()); n != 0 {
		t.Fatalf("%d memories left after clearing", n)
	}
	if c.get("/api/memories/stats").Want(200).Obj()["total"] != 0.0 {
		t.Fatalf("stats total not 0 after clearing")
	}
}
