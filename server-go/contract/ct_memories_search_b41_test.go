//go:build contract

package contract

import (
	"bytes"
	"testing"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// B41: POST /api/memories/search — filters, ordering, the access-count
// writes, and the LLM query rewrite (and its fallback to the original).
func TestMemoriesSearchB41(t *testing.T) {
	c := newClient(t)
	llm := ctLLM(t)
	_, model := ctProvider(t, c, llm, "custom")
	ctPatchSettingsUndo(t, c, map[string]any{"memory": map[string]any{"embeddingModel": model, "toolModel": model}})
	a := str(ctThread(t, c, nil)["id"])
	b := str(ctThread(t, c, nil)["id"])
	tag := uniq("ct-b41-tag")
	m1 := ctMemory(t, c, map[string]any{"content": uniq("ct b41 alpha: user likes oolong"), "threadId": a})
	m2 := ctMemory(t, c, map[string]any{"content": uniq("ct b41 beta: user lives in Kyoto"), "threadId": a, "metadata": map[string]any{"tags": []any{tag, "other"}}})
	m3 := ctMemory(t, c, map[string]any{"content": uniq("ct b41 gamma"), "threadId": b, "metadata": map[string]any{"tags": []any{tag}}})

	search := func(body map[string]any) map[string]any {
		t.Helper()
		body["rewriteQuery"] = false
		return c.post("/api/memories/search", body).Want(200).Obj()
	}
	ids := func(r map[string]any) []string {
		var out []string
		for _, x := range r["results"].([]any) {
			out = append(out, str(dig(x, "id")))
		}
		return out
	}

	// route: POST /api/memories/search
	r := search(map[string]any{"query": "  " + str(m1["content"]) + " ", "threadId": a, "threshold": -2, "limit": 50})
	if got := ids(r); len(got) != 2 || got[0] != str(m1["id"]) || got[1] != str(m2["id"]) {
		t.Fatalf("threadId search ids %v, want [%s %s]", got, m1["id"], m2["id"])
	}
	if r["originalQuery"] != str(m1["content"]) {
		t.Fatalf("originalQuery %q", r["originalQuery"])
	}
	if _, has := r["rewrittenQuery"]; has {
		t.Fatalf("rewriteQuery:false answered rewrittenQuery %v", r["rewrittenQuery"])
	}
	s0, _ := dig(r, "results", 0, "score").(float64)
	s1, _ := dig(r, "results", 1, "score").(float64)
	if !(s0 >= s1) || s0 < 0.999 {
		t.Fatalf("scores %v %v: the exact content should score ~1 and come first", s0, s1)
	}
	// The results carry the rows as they were; the access counts move after.
	if v := dig(r, "results", 0, "metadata", "accessCount"); v != 0.0 {
		t.Fatalf("first search result already counted: %v", v)
	}
	got := c.get("/api/memories/" + esc(str(m1["id"]))).Want(200).Obj()
	if dig(got, "metadata", "accessCount") != 1.0 || str(dig(got, "metadata", "lastAccessedAt")) == "" {
		t.Fatalf("after one search: %v", got["metadata"])
	}
	r = search(map[string]any{"query": str(m1["content"]), "threadId": a, "threshold": -2, "limit": 1})
	if got := ids(r); len(got) != 1 || got[0] != str(m1["id"]) {
		t.Fatalf("limit 1: %v", got)
	}
	if dig(r, "results", 0, "metadata", "accessCount") != 1.0 {
		t.Fatalf("second search shows accessCount %v, want 1", dig(r, "results", 0, "metadata", "accessCount"))
	}
	if n := dig(c.get("/api/memories/"+esc(str(m1["id"]))).Want(200).Obj(), "metadata", "accessCount"); n != 2.0 {
		t.Fatalf("after two searches accessCount %v", n)
	}

	// tags: any of them, across threads.
	r = search(map[string]any{"query": "kyoto", "tags": []any{"nope", tag}, "threshold": -2, "limit": 100})
	if got := ids(r); len(got) != 2 || !(contains(got, str(m2["id"])) && contains(got, str(m3["id"]))) {
		t.Fatalf("tags search %v, want %s and %s", got, m2["id"], m3["id"])
	}
	// A threshold above every score finds nothing (and counts nothing).
	r = search(map[string]any{"query": "kyoto", "threadId": b, "threshold": 1.5})
	if got := ids(r); len(got) != 0 {
		t.Fatalf("threshold 1.5: %v", got)
	}
	if n := dig(c.get("/api/memories/"+esc(str(m3["id"]))).Want(200).Obj(), "metadata", "accessCount"); n != 1.0 {
		t.Fatalf("m3 accessCount %v, want 1 (the tags search only)", n)
	}
	errContains(t, c.post("/api/memories/search", map[string]any{"query": "   "}).Want(400), "Query is required")

	// The rewrite (memory.queryRewriting defaults on): the memory tool model
	// turns the query into search terms, and those are embedded.
	llm.Once(bodyHas("query optimizer for semantic memory search"), mockllm.Reply{Text: "  " + str(m3["content"]) + "\n"})
	r = c.post("/api/memories/search", map[string]any{"query": "where do I live?", "threadId": b, "threshold": -2}).Want(200).Obj()
	if r["rewrittenQuery"] != str(m3["content"]) || r["originalQuery"] != "where do I live?" {
		t.Fatalf("rewrite: %v / %v", r["originalQuery"], r["rewrittenQuery"])
	}
	if got := ids(r); len(got) != 1 || got[0] != str(m3["id"]) {
		t.Fatalf("rewritten search ids %v", got)
	}
	if s, _ := dig(r, "results", 0, "score").(float64); s < 0.999 {
		t.Fatalf("the rewritten query was not what got embedded: score %v", s)
	}
	gen := 0
	for _, q := range llm.RequestsOf(mockllm.KindChat, mockllm.KindResponses) {
		if bytes.Contains(q.Body, []byte("query optimizer for semantic memory search")) {
			gen++
			if !bytes.Contains(q.Body, []byte("where do I live?")) {
				t.Fatalf("rewrite request lacks the query: %s", q.Body)
			}
		}
	}
	if gen != 1 {
		t.Fatalf("%d rewrite requests, want 1", gen)
	}
	// A failing tool model falls back to the original query.
	llm.Once(bodyHas("query optimizer for semantic memory search"), mockllm.Reply{Status: 400, ErrorMessage: "ct-b41 refused"})
	r = c.post("/api/memories/search", map[string]any{"query": " ct b41 fallback ", "rewriteQuery": true, "threadId": b}).Want(200).Obj()
	if r["rewrittenQuery"] != "ct b41 fallback" {
		t.Fatalf("fallback rewrittenQuery %v", r["rewrittenQuery"])
	}
}
