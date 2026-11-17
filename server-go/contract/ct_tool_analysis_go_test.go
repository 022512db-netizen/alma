//go:build contract

package contract

import (
	"bytes"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// go-bridge(tool-analysis): a turn with auto tool selection asks the tool
// model (Go's internal/toolanalysis in go mode, analyzeToolsForMessage in
// node mode), reports its stages on /ws/threads and offers the turn's model
// the tools it picked.
func TestToolAnalysisAutoTurn(t *testing.T) {
	c := newClient(t)
	llm := ctLLM(t)
	model := b5Provider(t, c, llm, "openai", nil, nil)
	mcToolModel(t, c, model)
	tag := uniq("ct-tana")

	isAnalysis := func(r *mockllm.Request) bool {
		return bytes.Contains(r.Body, []byte("tool selection assistant")) && bytes.Contains(r.Body, []byte(tag))
	}
	llm.On(isAnalysis, mockllm.Reply{Text: `{"tools":["bash","NoSuchTool"],"reasoning":"run it"}`})
	llm.On(func(r *mockllm.Request) bool { return r.Stream && strings.Contains(r.LastUserText(), tag) }, mockllm.Reply{Text: "done " + tag})

	tid := str(ctThread(t, c, map[string]any{"model": model})["id"])
	ws := wsDial(t, "/ws/threads")
	mark := ws.mark()
	ws.send(map[string]any{"type": "generate_response", "data": map[string]any{
		"threadId": tid, "model": model, "enabledMCPServerIds": []string{}, "tools": []string{"__auto__"},
		"userMessage": map[string]any{"role": "user", "parts": []any{map[string]any{"type": "text", "text": "list my files " + tag}}},
	}})
	evs := turnEvents(t, ws, mark, tid)
	if indexOf(evs, 0, isType("generation_completed")) < 0 {
		t.Fatalf("turn did not complete; types %v", evTypes(evs))
	}

	var stages []string
	var selected any
	for _, e := range evs {
		if e["type"] == "tool_analysis_progress" {
			stages = append(stages, str(dig(e, "data", "stage")))
			if dig(e, "data", "stage") == "ready" {
				selected = dig(e, "data", "selectedTools")
			}
		}
	}
	if strings.Join(stages, ",") != "analyzing,selecting,ready" || string(mustJSON(selected)) != `["Bash"]` {
		t.Fatalf("progress %v selected %s", stages, mustJSON(selected))
	}

	var analyses int
	var turn *mockllm.Request
	for _, k := range []mockllm.Kind{mockllm.KindResponses, mockllm.KindChat} {
		reqs := llm.RequestsOf(k)
		for i := range reqs {
			if isAnalysis(&reqs[i]) {
				analyses++
			} else if reqs[i].Stream && strings.Contains(reqs[i].LastUserText(), tag) {
				turn = &reqs[i]
			}
		}
	}
	if analyses != 1 {
		t.Fatalf("tool model asked %d times", analyses)
	}
	if turn == nil || !slices.Contains(turn.ToolNames(), "Bash") {
		var names []string
		if turn != nil {
			names = turn.ToolNames()
		}
		t.Fatalf("the turn's tools %v lack the pick", names)
	}
}
