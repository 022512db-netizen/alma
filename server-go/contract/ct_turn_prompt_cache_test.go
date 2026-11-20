//go:build contract

package contract

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// go-bridge(turnpromptcache): where a turn's first request carries prompt-
// cache markers (Go's applyCaching + buildSystemWithCacheControl in go mode,
// prepareTurnRequest's in node mode). Each leg runs two turns on one thread;
// the second turn's request is reduced to the JSON paths of every cache key
// and the number of system blocks. The golden is recorded in node mode:
//
//	CT_UPDATE_GOLDEN=1 CT_RUN=TestTurnPromptCache sh server-go/scripts/contract.sh node
//	CT_RUN=TestTurnPromptCache sh server-go/scripts/contract.sh go
//	ALMA_NODE_TURN_PROMPT_CACHE=1 CT_RUN=TestTurnPromptCache sh server-go/scripts/contract.sh go
func TestTurnPromptCache(t *testing.T) {
	c := newClient(t)
	llm := ctLLM(t)
	// Retrieved memories are a text part of their own in the user message, and
	// the second turn drops them only when they match the first turn's. What
	// earlier tests left in the memory store decided that, so in a full run
	// the second message sometimes had a part more and its cache marker moved
	// (content[1] -> content[2]). The legs read the markers, not memories.
	ctPatchSettingsUndo(t, c, map[string]any{"memory": map[string]any{"autoRetrieve": false}})
	var lines []string
	for _, leg := range []struct {
		label, typ string
		extra      map[string]any
		kind       mockllm.Kind
	}{
		{"anthropic", "anthropic", nil, mockllm.KindAnthropic},
		{"custom-chat", "custom", map[string]any{"apiFormat": "openai-chat"}, mockllm.KindChat},
		{"custom-anthropic", "custom", map[string]any{"apiFormat": "anthropic"}, mockllm.KindAnthropic},
		{"openrouter", "openrouter", nil, mockllm.KindChat},
	} {
		model := b5Provider(t, c, llm, leg.typ, leg.extra, nil)
		tag := uniq("ct-tpc")
		llm.On(func(r *mockllm.Request) bool { return r.IsGeneration() && strings.Contains(r.LastUserText(), tag) }, mockllm.Reply{Text: "done " + tag})
		tid := str(ctThread(t, c, map[string]any{"model": model})["id"])
		ws := wsDial(t, "/ws/threads")
		for n := 1; n <= 2; n++ {
			evs := turnEvents(t, ws, generate(t, ws, tid, model, fmt.Sprintf("turn %d %s", n, tag)), tid)
			if indexOf(evs, 0, isType("generation_completed")) < 0 {
				t.Fatalf("%s turn %d: did not complete; types %v", leg.label, n, evTypes(evs))
			}
		}
		var req *mockllm.Request
		for _, r := range llm.RequestsOf(leg.kind) {
			if r.IsGeneration() && strings.Contains(r.LastUserText(), "turn 2 "+tag) {
				req = &r
				break
			}
		}
		if req == nil {
			t.Fatalf("%s: no second-turn %s request", leg.label, leg.kind)
		}
		var body any
		if err := json.Unmarshal(req.Body, &body); err != nil {
			t.Fatalf("%s: body: %v", leg.label, err)
		}
		var paths []string
		tpcCachePaths(body, "", &paths)
		sort.Strings(paths)
		systems := 0
		if sys, ok := req.JSON["system"].([]any); ok {
			systems = len(sys)
		} else if msgs, ok := req.JSON["messages"].([]any); ok {
			for _, m := range msgs {
				if mm, ok := m.(map[string]any); ok && mm["role"] == "system" {
					systems++
				}
			}
		}
		lines = append(lines, fmt.Sprintf("%s systems=%d %s", leg.label, systems, strings.Join(paths, " ")))
	}
	goldenCompare(t, "turn-prompt-cache.golden.txt", lines)
}

// tpcCachePaths collects the path of every cache marker key under v.
func tpcCachePaths(v any, path string, out *[]string) {
	switch x := v.(type) {
	case map[string]any:
		for k, e := range x {
			switch k {
			case "cache_control", "cacheControl", "cachePoint", "copilot_cache_control":
				*out = append(*out, path+"."+k+"="+string(mustJSON(e)))
				continue
			}
			tpcCachePaths(e, path+"."+k, out)
		}
	case []any:
		for i, e := range x {
			tpcCachePaths(e, fmt.Sprintf("%s[%d]", path, i), out)
		}
	}
}
