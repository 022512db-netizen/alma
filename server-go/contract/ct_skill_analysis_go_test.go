//go:build contract

package contract

import (
	"bytes"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// go-bridge(skill-analysis): a turn with auto skill selection asks the tool
// model (Go's toolanalysis.ServeSkills in go mode, analyzeSkillsForMessage
// in node mode), reports its stages on /ws/threads.
func TestSkillAnalysisAutoTurn(t *testing.T) {
	c := newClient(t)
	ctSkillsCleanup(t, c)
	llm := ctLLM(t)
	model := b5Provider(t, c, llm, "openai", nil, nil)
	mcToolModel(t, c, model)
	tag := uniq("ct-sana")
	name := uniq("ct-skillpick")
	id := ctSkillID(ctWriteSkill(t, ctPersonalSkillsPath(t, c), name, ctSkillMD(name, "Picks "+tag, "", "\n# Body\n")))
	c.post("/api/skills/refresh", map[string]any{}).Want(200)

	isAnalysis := func(r *mockllm.Request) bool {
		return bytes.Contains(r.Body, []byte("skill selection assistant")) && bytes.Contains(r.Body, []byte("use it "+tag))
	}
	llm.On(isAnalysis, mockllm.Reply{Text: `{"skillIds":["` + strings.ToUpper(name) + `","nope"],"reasoning":"named"}`})
	llm.On(func(r *mockllm.Request) bool { return r.Stream && strings.Contains(r.LastUserText(), tag) }, mockllm.Reply{Text: "done " + tag})

	tid := str(ctThread(t, c, map[string]any{"model": model})["id"])
	ws := wsDial(t, "/ws/threads")
	mark := ws.mark()
	ws.send(map[string]any{"type": "generate_response", "data": map[string]any{
		"threadId": tid, "model": model, "enabledMCPServerIds": []string{},
		"userMessage": map[string]any{"role": "user", "parts": []any{map[string]any{"type": "text", "text": "use it " + tag}}},
	}})
	evs := turnEvents(t, ws, mark, tid)
	if indexOf(evs, 0, isType("generation_completed")) < 0 {
		t.Fatalf("turn did not complete; types %v", evTypes(evs))
	}
	var stages []string
	var selected any
	for _, e := range evs {
		if e["type"] == "skill_analysis_progress" {
			stages = append(stages, str(dig(e, "data", "stage")))
			if dig(e, "data", "stage") == "ready" {
				selected = dig(e, "data", "selectedSkills")
			}
		}
	}
	if strings.Join(stages, ",") != "analyzing,selecting,ready" || string(mustJSON(selected)) != `["`+id+`"]` {
		t.Fatalf("progress %v selected %s", stages, mustJSON(selected))
	}
	var analyses int
	for _, k := range []mockllm.Kind{mockllm.KindResponses, mockllm.KindChat} {
		reqs := llm.RequestsOf(k)
		for i := range reqs {
			if isAnalysis(&reqs[i]) {
				analyses++
			}
		}
	}
	if analyses != 1 {
		t.Fatalf("tool model asked %d times", analyses)
	}
}
