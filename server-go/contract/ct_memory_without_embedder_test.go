//go:build contract

package contract

import (
	"database/sql"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// One custom provider, memory on, no embedding model and no tool model: the
// setup of a server someone put on a cloud machine and chatted with for five
// days, with nothing remembered and nothing said (Discord: fan). Extraction
// goes to the chat's own model, the memory is stored without a vector and
// found by its words, and gets its vector once an embedding model is set.
func TestMemoryWithoutAnEmbedder(t *testing.T) {
	if ctServer() == "node" {
		t.Skip("Node stores nothing without an embedding provider")
	}
	c := newClient(t)
	llm := ctLLM(t)
	model := b5Provider(t, c, llm, "custom", nil, nil)
	c.del("/api/memories")
	t.Cleanup(func() { c.del("/api/memories") })
	ctPatchSettingsUndo(t, c, map[string]any{
		"toolModel": map[string]any{"model": ""},
		"memory":    map[string]any{"enabled": true, "autoRetrieve": true, "autoSummarize": true, "toolModel": "", "embeddingModel": ""},
	})
	tag := uniq("hives")
	fact := "The user keeps bees in two " + tag
	llm.On(isMemoryReq, mockllm.Reply{Text: `[{"operation":"add","content":"` + fact + `","durability":"permanent"}]`})
	llm.On(func(r *mockllm.Request) bool { return r.Stream }, mockllm.Reply{Text: "noted"})
	db := ctDB(t)
	tid := str(ctThread(t, c, map[string]any{"model": model, "title": "fixed " + tag})["id"])
	ws := wsDial(t, "/ws/threads")

	evs := turnEvents(t, ws, generate(t, ws, tid, model, "I keep bees in two "+tag), tid)
	if indexOf(evs, 0, isType("generation_completed")) < 0 {
		t.Fatal("the first turn did not complete")
	}
	id := waitMemory(t, db, fact)
	// vec0's own table of ids: the module isn't loaded in this process.
	var n int
	if err := db.QueryRow(`SELECT count(*) FROM memory_embeddings_rowids`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("%d vectors, err %v", n, err)
	}
	if n := len(llm.RequestsOf(mockllm.KindEmbeddings)); n != 0 {
		t.Fatalf("%d embedding requests with no embedding model", n)
	}
	r := c.post("/api/memories/search", map[string]any{"query": "where are the " + tag, "rewriteQuery": false}).Want(200).Obj()
	if res, _ := r["results"].([]any); len(res) != 1 || r["byWords"] != true {
		t.Fatalf("search by words = %v", r)
	}

	// The next chat is told, and the hint about the missing model stays.
	other := str(ctThread(t, c, map[string]any{"model": model, "title": "other " + tag})["id"])
	from := len(llm.Requests())
	evs = turnEvents(t, ws, generate(t, ws, other, model, "how are my "+tag), other)
	if indexOf(evs, 0, isType("generation_completed")) < 0 {
		t.Fatal("the second turn did not complete")
	}
	told := false
	for _, req := range llm.Requests()[from:] {
		told = told || req.Stream && strings.Contains(string(req.Body), fact)
	}
	if !told {
		t.Fatal("the reply's request does not hold the memory")
	}
	if !strings.Contains(fmt.Sprint(evs), "noEmbeddingModel") {
		t.Fatal("nothing says that no embedding model is set")
	}

	// An embedding model is set: the next turn gives the memory its vector.
	pid, _, _ := strings.Cut(model, ":")
	ctPatchSettingsUndo(t, c, map[string]any{"memory": map[string]any{"embeddingModel": pid + ":embed"}})
	turnEvents(t, ws, generate(t, ws, other, model, "and the honey of "+tag), other)
	for end := time.Now().Add(20 * time.Second); ; time.Sleep(200 * time.Millisecond) {
		if err := db.QueryRow(`SELECT count(*) FROM memory_embeddings_rowids WHERE id = ?`, id).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n == 1 {
			break
		}
		if time.Now().After(end) {
			t.Fatal("the memory got no vector")
		}
	}
}

func waitMemory(t *testing.T, db *sql.DB, content string) string {
	t.Helper()
	for end := time.Now().Add(20 * time.Second); ; time.Sleep(200 * time.Millisecond) {
		var id string
		if db.QueryRow(`SELECT id FROM memories WHERE content = ?`, content).Scan(&id) == nil {
			return id
		}
		if time.Now().After(end) {
			t.Fatalf("%q was not stored", content)
		}
	}
}
