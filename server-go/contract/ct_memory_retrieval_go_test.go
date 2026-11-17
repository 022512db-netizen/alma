//go:build contract

package contract

import (
	"bytes"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// go-bridge(memory-retrieval): a turn retrieves the memories nearest the
// user's message (Go's memories.ServeRetrieval in go mode,
// retrieveMemoriesForContext in node mode), reports its stages on
// /ws/threads and puts them in the turn's instructions.
func TestMemoryRetrievalTurn(t *testing.T) {
	c := newClient(t)
	llm := ctLLM(t)
	model := b5Provider(t, c, llm, "openai", nil, nil)
	_, embed := ctProvider(t, c, llm, "custom")
	ctPatchSettingsUndo(t, c, map[string]any{"memory": map[string]any{
		"enabled": true, "autoRetrieve": true, "autoSummarize": false, "queryRewriting": false,
		"embeddingModel": embed, "maxRetrievedMemories": 3, "similarityThreshold": -2,
	}})
	tag := uniq("ct-memret")
	content := "user drinks oolong " + tag
	m := ctMemory(t, c, map[string]any{"content": content, "metadata": map[string]any{"tags": []any{"tea"}}})
	llm.On(func(r *mockllm.Request) bool { return r.Stream && strings.Contains(r.LastUserText(), tag) }, mockllm.Reply{Text: "done " + tag})

	tid := str(ctThread(t, c, map[string]any{"model": model})["id"])
	ws := wsDial(t, "/ws/threads")
	mark := ws.mark()
	ws.send(map[string]any{"type": "generate_response", "data": map[string]any{
		"threadId": tid, "model": model, "enabledMCPServerIds": []string{},
		"userMessage": map[string]any{"role": "user", "parts": []any{map[string]any{"type": "text", "text": content}}},
	}})
	evs := turnEvents(t, ws, mark, tid)
	if indexOf(evs, 0, isType("generation_completed")) < 0 {
		t.Fatalf("turn did not complete; types %v", evTypes(evs))
	}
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
	if strings.Join(stages, ",") != "retrieving,ready" || str(dig(first, "id")) != str(m["id"]) || str(dig(first, "content")) != content {
		t.Fatalf("progress %v first %s", stages, mustJSON(first))
	}
	var turn *mockllm.Request
	for _, k := range []mockllm.Kind{mockllm.KindResponses, mockllm.KindChat} {
		reqs := llm.RequestsOf(k)
		for i := range reqs {
			if reqs[i].Stream && strings.Contains(reqs[i].LastUserText(), tag) {
				turn = &reqs[i]
			}
		}
	}
	if turn == nil || !bytes.Contains(turn.Body, []byte("## Relevant Memories")) || !bytes.Contains(turn.Body, []byte("1. "+content+" [tea] [Memory saved-at: ")) {
		t.Fatalf("the turn's instructions lack the memory")
	}
	if n := dig(c.get("/api/memories/"+esc(str(m["id"]))).Want(200).Obj(), "metadata", "accessCount"); n != 1.0 {
		t.Fatalf("accessCount %v", n)
	}
}
