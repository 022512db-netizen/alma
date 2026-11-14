//go:build contract

package contract

import (
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// B10: DeepSeek's Responses models (createDeepSeekLanguageModel's Responses
// branch; Go: internal/turns/deepseekresponses.go). A tool turn goes to
// <baseURL>/responses with store=false and replays the turn locally; the
// thread's effort becomes reasoning.effort with the system prompt kept as
// role system; DeepSeek's reasoning_text stream is persisted as reasoning.
// With ALMA_GO_TURNS=1 the go modes stream these turns in Go.
func TestB10DeepSeekResponsesTurn(t *testing.T) {
	c := newClient(t)
	const modelID = "deepseek-v4-flash"
	newProvider := func(t *testing.T, llm *mockllm.Server) string {
		id := uniq("ct-b10-deepseek")
		c.post("/api/providers", map[string]any{
			"id": id, "name": "CT B10 deepseek", "type": "deepseek", "apiKey": "ct-key", "baseURL": llm.URL + "/v1",
			"enabled": true, "models": []string{modelID},
		}).Want(201)
		t.Cleanup(func() { c.del("/api/providers/" + esc(id)) })
		entry := map[string]any{"id": modelID, "capabilityOverrides": map[string]any{"functionCalling": true, "reasoning": true}}
		c.put("/api/providers/"+esc(id)+"/models", map[string]any{"models": []string{modelID}, "availableModels": []any{entry}}).Want(200)
		return id + ":" + modelID
	}

	t.Run("tool turn", func(t *testing.T) {
		llm := ctLLM(t)
		model := newProvider(t, llm)
		first, second, follow := b5ToolTurn(t, c, llm, model, mockllm.KindResponses, "ct-b10-ds")
		for i, r := range []mockllm.Request{first, second, follow} {
			if r.Path != "/v1/responses" || r.Header.Get("Authorization") != "Bearer ct-key" || r.Model != modelID {
				t.Fatalf("request %d: %s model=%s headers=%v", i, r.Path, r.Model, r.Header)
			}
			if r.JSON["store"] != false {
				t.Fatalf("request %d store = %v", i, r.JSON["store"])
			}
		}
		if strings.Contains(string(follow.Body), `"item_reference"`) {
			t.Fatalf("follow-up refers to items DeepSeek never stored: %.2000s", follow.Body)
		}
	})

	t.Run("reasoning", func(t *testing.T) {
		llm := ctLLM(t)
		model := newProvider(t, llm)
		const tag = "ct-b10-ds-think"
		llm.On(tfStream(tag), mockllm.Reply{Reasoning: "We need answer briefly.", ReasoningText: true, Text: "two"})
		tid := str(ctThread(t, c, map[string]any{"model": model, "reasoningEffort": "low"})["id"])
		ws := wsDial(t, "/ws/threads")
		evs := turnEvents(t, ws, generate(t, ws, tid, model, tag), tid)
		if indexOf(evs, 0, isType("generation_completed")) < 0 {
			t.Fatalf("turn did not complete; types %v", evTypes(evs))
		}
		var req *mockllm.Request
		reqs := llm.RequestsOf(mockllm.KindResponses)
		for i := range reqs {
			if reqs[i].Stream && strings.Contains(reqs[i].LastUserText(), tag) {
				req = &reqs[i]
			}
		}
		if req == nil {
			t.Fatal("no Responses request")
		}
		if eff := dig(req.JSON, "reasoning", "effort"); eff != "low" {
			t.Fatalf("reasoning = %v", req.JSON["reasoning"])
		}
		if _, ok := dig(req.JSON, "reasoning").(map[string]any)["summary"]; ok {
			t.Fatalf("reasoning asks for a summary: %v", req.JSON["reasoning"])
		}
		input, _ := req.JSON["input"].([]any)
		if len(input) == 0 || dig(input[0], "role") != "system" {
			t.Fatalf("first input item: %v", input)
		}
		msgs := c.get("/api/threads/" + esc(tid) + "/messages").Want(200).Arr()
		if len(msgs) != 2 || !strings.Contains(assistantText(msgs[1]), "two") {
			t.Fatalf("persisted %d messages: %v", len(msgs), msgs)
		}
		var reasoning string
		parts, _ := dig(msgs[1], "message", "parts").([]any)
		for _, p := range parts {
			if m, _ := p.(map[string]any); m["type"] == "reasoning" {
				reasoning += str(m["text"])
			}
		}
		if reasoning != "We need answer briefly." {
			t.Fatalf("reasoning part = %q; parts %v", reasoning, parts)
		}
	})
}
