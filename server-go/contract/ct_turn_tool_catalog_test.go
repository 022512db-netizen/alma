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

// go-bridge(turntoolcatalog), request build R6: Gemini's AttemptCompletion
// decision and the tool's push onto the initial active tools
// (prepareTurnRequest's block in node mode; Go's runner, from prepare's
// inputs, for a Go turn in go mode). Each leg's turn answers with text, so a
// Gemini turn's AttemptCompletion loop shows in how many requests it sends.
// The golden keeps, per leg, the request count and each request's offered
// tools in order and its body without system prompt and messages.
//
//	CT_UPDATE_GOLDEN=1 CT_RUN='TestCtTurnToolCatalog$' sh server-go/scripts/contract.sh node
//	CT_RUN='TestCtTurnToolCatalog$' sh server-go/scripts/contract.sh go
//	ALMA_NODE_GEN_TOOL_CATALOG=1 CT_RUN='TestCtTurnToolCatalog$' sh server-go/scripts/contract.sh go
func TestCtTurnToolCatalog(t *testing.T) {
	inGo := b24Turns() && os.Getenv("ALMA_NODE_GEN_TOOL_CATALOG") != "1" && os.Getenv("ALMA_NODE_TURN_ATTEMPT_COMPLETION") != "1" &&
		os.Getenv("ALMA_NODE_GEN_OWNER") != "1" && os.Getenv("ALMA_NODE_GEN_REGISTRY") != "1"
	decided := func() int { return strings.Count(b24Log(t), ": attempt completion decided in Go") }
	c := newClient(t)
	llm := ctLLM(t)
	chat := map[string]any{"apiFormat": "openai-chat"}
	var lines []string
	for _, leg := range []struct {
		label, typ, path, model string
		extra                   map[string]any
		kind                    mockllm.Kind
	}{
		{"google gemini", "google", "/v1beta", "gemini-ct-cat", nil, mockllm.KindGoogle},
		{"custom gemini", "custom", "/v1", "mock-gemini-cat", chat, mockllm.KindChat},
		{"custom claude", "custom", "/v1", "mock-claude-cat", chat, mockllm.KindChat},
	} {
		model := b6Provider(t, c, leg.typ, llm.URL+leg.path, leg.model, leg.extra)
		tag := uniq("ct-tcat")
		llm.On(func(r *mockllm.Request) bool { return r.IsGeneration() && strings.Contains(r.LastUserText(), tag) }, mockllm.Reply{Text: "done " + tag})
		tid := str(ctThread(t, c, map[string]any{"model": model})["id"])
		ws := wsDial(t, "/ws/threads")
		before := decided()
		evs := turnEvents(t, ws, generate(t, ws, tid, model, "finish "+tag), tid)
		if indexOf(evs, 0, isType("generation_completed")) < 0 {
			t.Fatalf("%s: turn did not complete; types %v", leg.label, evTypes(evs))
		}
		var reqs []*mockllm.Request
		all := llm.RequestsOf(leg.kind)
		for i := range all {
			r := &all[i]
			// The turn's own requests carry tools (a title's does not).
			if r.IsGeneration() && strings.Contains(string(r.Body), tag) && len(r.ToolNames()) > 0 {
				reqs = append(reqs, r)
			}
		}
		if len(reqs) == 0 {
			t.Fatalf("%s: no %s generation request", leg.label, leg.kind)
		}
		if got := decided() - before; b24HasLog(t) && inGo && got == 0 {
			t.Fatalf("%s: Go did not decide AttemptCompletion", leg.label)
		} else if !inGo && got != 0 {
			t.Fatalf("%s: Go decided AttemptCompletion (%d)", leg.label, got)
		}
		lines = append(lines, fmt.Sprintf("%s: %d requests", leg.label, len(reqs)))
		for i, req := range reqs {
			var keys []string
			for k := range req.JSON {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			var fields []string
			for _, k := range keys {
				switch k {
				case "system", "systemInstruction", "messages", "contents", "tools":
					fields = append(fields, fmt.Sprintf("%q:<%s>", k, k))
				default:
					b, _ := json.Marshal(req.JSON[k])
					fields = append(fields, fmt.Sprintf("%q:%s", k, strings.ReplaceAll(string(b), tag, "<tag>")))
				}
			}
			lines = append(lines, fmt.Sprintf("  #%d tools %s", i, strings.Join(req.ToolNames(), ",")))
			lines = append(lines, fmt.Sprintf("  #%d {%s}", i, strings.Join(fields, ",")))
		}
	}
	goldenCompare(t, "turn-tool-catalog.golden.txt", lines)
}
