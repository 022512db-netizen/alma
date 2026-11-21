//go:build contract

package contract

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// go-bridge(turnmaxout), request build R2: the maxOutputTokens a turn's
// request carries (prepareTurnRequest's block in node mode; Go's runner,
// from prepare's inputs, for a Go turn in go mode). Five turns: Anthropic
// (explicit, the model's capability), Anthropic with a model override, an
// OpenAI-compatible model without one (none sent), with one (sent), and a
// "gpt" id with one (sent: the Copilot rule is the provider type's). The
// golden keeps each generation request's body without its system prompt,
// messages and tools (those carry the machine's prompt), verbatim.
//
//	CT_UPDATE_GOLDEN=1 CT_RUN='TestCtTurnMaxOutput$' sh server-go/scripts/contract.sh node
//	CT_RUN='TestCtTurnMaxOutput$' sh server-go/scripts/contract.sh go
func TestCtTurnMaxOutput(t *testing.T) {
	inGo := b24Turns() && os.Getenv("ALMA_NODE_GEN_MAX_OUTPUT_TOKENS") != "1" && os.Getenv("ALMA_NODE_GEN_OWNER") != "1" &&
		os.Getenv("ALMA_NODE_GEN_REGISTRY") != "1"
	inGoCount := func() int { return strings.Count(b24Log(t), "maxOutputTokens worked out in Go") }
	c := newClient(t)
	llm := ctLLM(t)
	chat := map[string]any{"apiFormat": "openai-chat"}
	over := func(n int) map[string]any {
		return map[string]any{"capabilityOverrides": map[string]any{"functionCalling": true, "maxOutputTokens": n}}
	}
	var lines []string
	for _, leg := range []struct {
		label, typ string
		extra      map[string]any
		model      map[string]any
		kind       mockllm.Kind
	}{
		{"anthropic", "anthropic", nil, nil, mockllm.KindAnthropic},
		{"anthropic override", "anthropic", nil, over(3333), mockllm.KindAnthropic},
		{"custom", "custom", chat, nil, mockllm.KindChat},
		{"custom override", "custom", chat, over(777), mockllm.KindChat},
		{"custom gpt override", "custom", chat, map[string]any{"id": "mock-gpt-ct", "capabilityOverrides": map[string]any{"functionCalling": true, "maxOutputTokens": 555}}, mockllm.KindChat},
	} {
		model := b5Provider(t, c, llm, leg.typ, leg.extra, leg.model)
		if id, _ := leg.model["id"].(string); id != "" {
			// b5Provider names the model mock-<type>; this leg's entry renamed it.
			model = model[:strings.LastIndex(model, ":")+1] + id
			pid := model[:strings.LastIndex(model, ":")]
			c.put("/api/providers/"+esc(pid)+"/models", map[string]any{"models": []string{id}, "availableModels": []any{leg.model}}).Want(200)
		}
		tag := uniq("ct-mot")
		llm.On(func(r *mockllm.Request) bool { return r.IsGeneration() && strings.Contains(r.LastUserText(), tag) }, mockllm.Reply{Text: "ok " + tag})
		tid := str(ctThread(t, c, map[string]any{"model": model})["id"])
		ws := wsDial(t, "/ws/threads")
		before := inGoCount()
		evs := turnEvents(t, ws, generate(t, ws, tid, model, "go "+tag), tid)
		if indexOf(evs, 0, isType("generation_completed")) < 0 {
			t.Fatalf("%s: turn did not complete; types %v", leg.label, evTypes(evs))
		}
		var req *mockllm.Request
		reqs := llm.RequestsOf(leg.kind)
		for i := range reqs {
			r := &reqs[i]
			// The turn's own request carries the longest system prompt (not a title's).
			if r.IsGeneration() && strings.Contains(r.LastUserText(), tag) &&
				(req == nil || len(r.Body) > len(req.Body)) {
				req = r
			}
		}
		if req == nil {
			t.Fatalf("%s: no %s generation request", leg.label, leg.kind)
		}
		if got := inGoCount() - before; b24HasLog(t) && inGo && got == 0 {
			t.Fatalf("%s: Go did not work out maxOutputTokens", leg.label)
		} else if !inGo && got != 0 {
			t.Fatalf("%s: Go worked out maxOutputTokens (%d)", leg.label, got)
		}
		var keys []string
		for k := range req.JSON {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		var fields []string
		for _, k := range keys {
			switch k {
			case "system", "messages", "tools":
				fields = append(fields, fmt.Sprintf("%q:<%s>", k, k))
			default:
				b, _ := json.Marshal(req.JSON[k])
				fields = append(fields, fmt.Sprintf("%q:%s", k, strings.ReplaceAll(string(b), tag, "<tag>")))
			}
		}
		lines = append(lines, leg.label+": {"+strings.Join(fields, ",")+"}")
	}
	goldenCompare(t, "turn-max-output.golden.txt", lines)
}
