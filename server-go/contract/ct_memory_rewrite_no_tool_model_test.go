//go:build contract

package contract

import (
	"bytes"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// go-bridge(tool-model, plugins empty): with query rewriting on, no tool
// model configured, no database provider auto-detection picks and no plugin
// provider registered, getMemoryToolModel is null and the turn's memory
// retrieval searches with the user's own words. Go used to defer the whole
// retrieval to Node there (only a plugin provider could have decided); it
// now answers null itself while Node says its registry is empty.
// ALMA_NODE_TOOL_MODEL_PLUGINS=1 keeps the old deferral.
func TestCtMemoryRewriteNoToolModel(t *testing.T) {
	c := newClient(t)
	llm := ctLLM(t)
	// custom providers: auto-detection has no preferred model for them.
	model := b5Provider(t, c, llm, "custom", nil, nil)
	_, embed := ctProvider(t, c, llm, "custom")
	ctPatchSettingsUndo(t, c, map[string]any{
		"toolModel": map[string]any{"model": ""},
		"memory": map[string]any{
			"enabled": true, "autoRetrieve": true, "autoSummarize": false, "queryRewriting": true, "toolModel": "",
			"embeddingModel": embed, "maxRetrievedMemories": 3, "similarityThreshold": -2,
		},
	})
	var lines []string
	for _, p := range []string{"/api/tool-model", "/api/tool-model/memory"} {
		r := c.get(p).Want(200).Obj()
		lines = append(lines, fmt.Sprintf("%s: model=%v isAutoDetected=%v", p, r["model"], r["isAutoDetected"]))
	}

	tag := uniq("ct-memrw")
	content := "user drinks pu-erh " + tag
	m := ctMemory(t, c, map[string]any{"content": content, "metadata": map[string]any{"tags": []any{"tea"}}})
	llm.On(func(r *mockllm.Request) bool { return r.Stream && strings.Contains(r.LastUserText(), tag) }, mockllm.Reply{Text: "done " + tag})

	logFrom := len(b24Log(t))
	tid := str(ctThread(t, c, map[string]any{"model": model})["id"])
	ws := wsDial(t, "/ws/threads")
	mark := ws.mark()
	ws.send(map[string]any{"type": "generate_response", "data": map[string]any{
		"threadId": tid, "model": model, "enabledMCPServerIds": []string{},
		"userMessage": map[string]any{"role": "user", "parts": []any{map[string]any{"type": "text", "text": content}}},
	}})
	evs := turnEvents(t, ws, mark, tid)
	lines = append(lines, fmt.Sprintf("completed: %v", indexOf(evs, 0, isType("generation_completed")) >= 0))
	var stages []string
	var first any
	for _, e := range evs {
		if e["type"] == "memory_retrieval_progress" {
			stages = append(stages, str(dig(e, "data", "stage")))
			if dig(e, "data", "stage") == "ready" {
				first = dig(e, "data", "retrievedMemories", 0)
			}
		}
	}
	lines = append(lines, "stages: "+strings.Join(stages, ","))
	lines = append(lines, fmt.Sprintf("first retrieved is the memory: %v", str(dig(first, "id")) == str(m["id"]) && str(dig(first, "content")) == content))

	var turn *mockllm.Request
	rewrites := 0
	for _, k := range []mockllm.Kind{mockllm.KindResponses, mockllm.KindChat} {
		reqs := llm.RequestsOf(k)
		for i := range reqs {
			if reqs[i].Stream && strings.Contains(reqs[i].LastUserText(), tag) {
				turn = &reqs[i]
			}
			if bytes.Contains(reqs[i].Body, []byte("Match the storage format")) && bytes.Contains(reqs[i].Body, []byte(tag)) {
				rewrites++
			}
		}
	}
	lines = append(lines, fmt.Sprintf("rewrite requests: %d", rewrites))
	lines = append(lines, fmt.Sprintf("memory in the turn's instructions: %v",
		turn != nil && bytes.Contains(turn.Body, []byte("## Relevant Memories")) && bytes.Contains(turn.Body, []byte("1. "+content+" [tea] [Memory saved-at: "))))
	lines = append(lines, fmt.Sprintf("accessCount: %v", dig(c.get("/api/memories/"+esc(str(m["id"]))).Want(200).Obj(), "metadata", "accessCount")))

	// Which process retrieved: the server log, in go mode.
	if b24Turns() && b24HasLog(t) {
		log := b24Log(t)[logFrom:]
		deferred := strings.Contains(log, "[GoMemoryRetrieval] fallback")
		nodeRewrite := strings.Contains(log, "No tool model available for query rewriting")
		if os.Getenv("ALMA_NODE_TOOL_MODEL_PLUGINS") == "1" {
			if !deferred || !nodeRewrite {
				t.Errorf("ALMA_NODE_TOOL_MODEL_PLUGINS=1: retrieval must stay in Node (fallback %v, Node rewrite %v)", deferred, nodeRewrite)
			}
		} else if deferred || nodeRewrite {
			t.Errorf("go mode: retrieval deferred to Node (fallback %v, Node rewrite %v)", deferred, nodeRewrite)
		}
	}
	if os.Getenv("ALMA_NODE_TOOL_MODEL_PLUGINS") == "1" && b24Turns() {
		// The deferral starts in Go, which has already sent "retrieving";
		// Node sends it again (stages retrieving,retrieving,ready).
		t.Logf("ALMA_NODE_TOOL_MODEL_PLUGINS=1: golden skipped; lines:\n%s", strings.Join(lines, "\n"))
		return
	}
	goldenCompare(t, "memory-rewrite-no-tool-model.golden.txt", lines)
}
