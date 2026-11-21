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

// go-bridge(turnprovideropts), request build R3: the provider options and
// reasoning effort a turn's request carries, and the stateless strip of its
// history (prepareTurnRequest's block in node mode; Go's runner, from
// prepare's inputs, for a Go turn in go mode). Reasoning models of five
// shapes — Anthropic, OpenAI (Responses), a custom OpenAI-compatible chat
// model, a custom store=false Responses model, Google — each run a turn and a
// follow-up; the follow-up's replayed assistant items show the strip. The
// golden keeps each generation body without its prompt, history and tools,
// verbatim, plus the follow-up's assistant items.
//
//	CT_UPDATE_GOLDEN=1 CT_RUN='TestCtTurnProviderOptions$' sh server-go/scripts/contract.sh node
//	CT_RUN='TestCtTurnProviderOptions$' sh server-go/scripts/contract.sh go
func TestCtTurnProviderOptions(t *testing.T) {
	inGo := b24Turns() && os.Getenv("ALMA_NODE_GEN_PROVIDER_OPTIONS") != "1" && os.Getenv("ALMA_NODE_GEN_OWNER") != "1" &&
		os.Getenv("ALMA_NODE_GEN_REGISTRY") != "1"
	inGoCount := func() int { return strings.Count(b24Log(t), "provider options worked out in Go") }
	c := newClient(t)
	llm := ctLLM(t)
	reasoning := map[string]any{"capabilityOverrides": map[string]any{"functionCalling": true, "reasoning": true}}
	var lines []string
	for _, leg := range []struct {
		label, typ string
		extra      map[string]any
		kind       mockllm.Kind
	}{
		{"anthropic", "anthropic", nil, mockllm.KindAnthropic},
		{"openai", "openai", nil, mockllm.KindResponses},
		{"custom chat", "custom", map[string]any{"apiFormat": "openai-chat"}, mockllm.KindChat},
		{"custom responses", "custom", map[string]any{"apiFormat": "openai-responses"}, mockllm.KindResponses},
		{"google", "google", nil, mockllm.KindGoogle},
	} {
		model := b5Provider(t, c, llm, leg.typ, leg.extra, reasoning)
		tid := str(ctThread(t, c, map[string]any{"model": model})["id"])
		for turn := 1; turn <= 2; turn++ {
			tag := uniq("ct-po")
			llm.On(func(r *mockllm.Request) bool { return r.IsGeneration() && strings.Contains(r.LastUserText(), tag) }, mockllm.Reply{Text: "ok " + tag})
			ws := wsDial(t, "/ws/threads")
			before := inGoCount()
			evs := turnEvents(t, ws, generate(t, ws, tid, model, "go "+tag), tid)
			if indexOf(evs, 0, isType("generation_completed")) < 0 {
				t.Fatalf("%s turn %d: did not complete; types %v", leg.label, turn, evTypes(evs))
			}
			var req *mockllm.Request
			reqs := llm.RequestsOf(leg.kind)
			for i := range reqs {
				r := &reqs[i]
				if r.IsGeneration() && strings.Contains(r.LastUserText(), tag) && (req == nil || len(r.Body) > len(req.Body)) {
					req = r
				}
			}
			if req == nil {
				t.Fatalf("%s turn %d: no %s generation request", leg.label, turn, leg.kind)
			}
			if got := inGoCount() - before; b24HasLog(t) && inGo && got == 0 {
				t.Fatalf("%s turn %d: Go did not work out the provider options", leg.label, turn)
			} else if !inGo && got != 0 {
				t.Fatalf("%s turn %d: Go worked out the provider options (%d)", leg.label, turn, got)
			}
			lines = append(lines, fmt.Sprintf("%s %d: %s", leg.label, turn, ctPOBody(req, tag, tid)))
			if turn == 2 {
				lines = append(lines, fmt.Sprintf("%s 2 replay: %s", leg.label, ctPOReplay(req)))
			}
		}
	}
	goldenCompare(t, "turn-provider-options.golden.txt", lines)
}

// ctPOBody is a request body without its prompt, history and tools.
func ctPOBody(req *mockllm.Request, tag, tid string) string {
	var keys []string
	for k := range req.JSON {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var fields []string
	for _, k := range keys {
		switch k {
		case "system", "messages", "tools", "instructions", "input", "contents", "systemInstruction":
			fields = append(fields, fmt.Sprintf("%q:<%s>", k, k))
		default:
			b, _ := json.Marshal(req.JSON[k])
			fields = append(fields, fmt.Sprintf("%q:%s", k, strings.ReplaceAll(strings.ReplaceAll(string(b), tag, "<tag>"), tid, "<thread>")))
		}
	}
	return "{" + strings.Join(fields, ",") + "}"
}

// ctPOReplay is what the follow-up replays of the first turn's answer: the
// assistant entries of its history, their text left out.
func ctPOReplay(req *mockllm.Request) string {
	var out []string
	add := func(v any) {
		b, _ := json.Marshal(v)
		out = append(out, string(b))
	}
	strip := func(m map[string]any) map[string]any {
		cp := map[string]any{}
		for k, v := range m {
			switch k {
			case "content", "text", "parts":
				cp[k] = "<text>"
			default:
				cp[k] = v
			}
		}
		return cp
	}
	for _, key := range []string{"messages", "input", "contents"} {
		list, _ := req.JSON[key].([]any)
		for _, e := range list {
			m, ok := e.(map[string]any)
			if !ok {
				continue
			}
			role, _ := m["role"].(string)
			typ, _ := m["type"].(string)
			if role == "assistant" || role == "model" || (typ != "" && typ != "message" && role == "") {
				add(strip(m))
			}
		}
	}
	return "[" + strings.Join(out, ",") + "]"
}
