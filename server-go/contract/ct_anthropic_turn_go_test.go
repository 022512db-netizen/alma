//go:build contract

package contract

import (
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// An 'anthropic' provider turn streams through the Messages API with the
// provider's key and the interleaved-thinking beta header, persists the
// reasoning and the reply, and a follow-up turn replays that history.
func TestChatTurnAnthropicProvider(t *testing.T) {
	c := newClient(t)
	llm := ctLLM(t)
	p, model := ctProvider(t, c, llm, "anthropic")
	// A real claude-* id gets tool use from the catalog; the mock id says so here.
	c.put("/api/providers/"+esc(str(p["id"]))+"/models", map[string]any{
		"models":          []string{"mock-anthropic"},
		"availableModels": []any{map[string]any{"id": "mock-anthropic", "capabilityOverrides": map[string]any{"functionCalling": true}}},
	}).Want(200)
	th := ctThread(t, c, map[string]any{"model": model})
	tid := str(th["id"])
	const reply = "Hello from the anthropic mock"
	llm.On(mockllm.MatchUserText("ct-anthropic-one"), mockllm.Reply{Reasoning: "pondering", Text: reply, ChunkSize: 7})
	llm.On(mockllm.MatchUserText("ct-anthropic-two"), mockllm.Reply{Text: "second"})

	ws := wsDial(t, "/ws/threads")
	evs := turnEvents(t, ws, generate(t, ws, tid, model, "ct-anthropic-one"), tid)
	if indexOf(evs, 0, isType("generation_completed")) < 0 {
		t.Fatalf("first turn did not complete; types %v", evTypes(evs))
	}

	var first *mockllm.Request
	for _, r := range llm.RequestsOf(mockllm.KindAnthropic) {
		if r.Stream && strings.Contains(r.LastUserText(), "ct-anthropic-one") {
			first = &r
		}
	}
	if first == nil {
		t.Fatal("no streamed Messages request for the turn")
	}
	if first.Path != "/v1/messages" || first.Model != "mock-anthropic" || first.Header.Get("x-api-key") != "ct-key" ||
		!strings.Contains(first.Header.Get("anthropic-beta"), "interleaved-thinking-2025-05-14") {
		t.Fatalf("request %s model=%s headers=%v", first.Path, first.Model, first.Header)
	}

	msgs := c.get("/api/threads/" + esc(tid) + "/messages").Want(200).Arr()
	if len(msgs) != 2 || assistantText(msgs[1]) != reply {
		t.Fatalf("persisted %d messages: %v", len(msgs), msgs)
	}
	var reasoning string
	parts, _ := dig(msgs[1], "message", "parts").([]any)
	for _, p := range parts {
		if dig(p, "type") == "reasoning" {
			reasoning += str(dig(p, "text"))
		}
	}
	if reasoning != "pondering" {
		t.Fatalf("persisted reasoning %q; parts %v", reasoning, parts)
	}

	evs = turnEvents(t, ws, generate(t, ws, tid, model, "ct-anthropic-two"), tid)
	if indexOf(evs, 0, isType("generation_completed")) < 0 {
		t.Fatalf("second turn did not complete; types %v", evTypes(evs))
	}
	var second *mockllm.Request
	for _, r := range llm.RequestsOf(mockllm.KindAnthropic) {
		if r.Stream && strings.Contains(r.LastUserText(), "ct-anthropic-two") {
			second = &r
		}
	}
	if second == nil || !strings.Contains(string(second.Body), reply) {
		t.Fatal("the follow-up request does not replay the first reply")
	}
	if n := len(c.get("/api/threads/" + esc(tid) + "/messages").Want(200).Arr()); n != 4 {
		t.Fatalf("%d messages after the follow-up, want 4", n)
	}
}
