//go:build contract

package contract

import (
	"bytes"
	"fmt"
	"os"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// go-bridge(aihubmix admission): a Task subagent on an aihubmix provider
// runs its model loop in Go, and a manual compaction whose summary model is
// one summarises with Go's model. Both of Node's builders pick the
// Responses API when AIHubMix's catalog lists a responses endpoint for the
// model (Node's lookup: aihubmixResponses); only server.ts's getAIModel (an
// inherited parent model, a turn's summary model) adds the Claude 3.7
// 128K-output beta, ai-model.ts's getRawAIModel (a Task's model) does not
// (aihubmixNoOutput128k). contract/testdata/aihubmix-admission.golden.txt is
// recorded in node mode:
//
//	CT_UPDATE_GOLDEN=1 CT_RUN=TestAihubmixAdmission sh scripts/contract.sh node
//	CT_RUN=TestAihubmixAdmission sh scripts/contract.sh go
//	ALMA_NODE_AIHUBMIX_ADMISSION=1 CT_RUN=TestAihubmixAdmission sh scripts/contract.sh go
//
// The catalog is B101's, from the suite's mock (ALMA_TEST_AUTH_BASE).
func TestAihubmixAdmission(t *testing.T) {
	c := newClient(t)
	auth := ctAuthServer(t)
	auth.json("GET", "/api.inferera.com/api/v1/models", 200, map[string]any{"data": []any{
		map[string]any{"model_id": "ct-gpt-r", "endpoints": "responses,chat_completions", "features": "tools"},
		map[string]any{"model_id": "claude-3-7-sonnet", "endpoints": []string{"chat_completions"}, "features": "tools"},
	}})
	from := 0
	if b24HasLog(t) {
		from = len(b24Log(t))
	}
	var lines []string
	runs := 0
	for _, tc := range []struct {
		model string
		kind  mockllm.Kind
	}{
		{"claude-3-7-sonnet", mockllm.KindChat},
		{"ct-gpt-r", mockllm.KindResponses},
	} {
		for _, inherit := range []bool{false, true} {
			label := tc.model + " pinned"
			if inherit {
				label = tc.model + " inherited"
			}
			runs++
			llm := ctLLM(t)
			typed := b6Provider(t, c, "aihubmix", llm.URL+"/v1/", tc.model, nil)
			parent := typed
			if !inherit {
				parent = b5Provider(t, c, llm, "custom", map[string]any{"apiFormat": "openai-chat"}, nil)
			}
			tag := uniq("ct-ahadm")
			subPrompt := "SUBTASK " + tag
			taskArgs := `{"description":"contract subtask","prompt":"` + subPrompt + `","subagent_type":"general-purpose"`
			if !inherit {
				taskArgs += `,"model":"` + typed + `"`
			}
			taskArgs += `}`
			parentCall, subCall := "call_parent_task", "call_sub_bash"
			subFinal := "SUBRESULT " + tag
			isParent := func(r *mockllm.Request) bool { return bytes.Contains(r.Body, []byte(tag+"-go")) }
			isSub := func(r *mockllm.Request) bool {
				return r.Stream && bytes.Contains(r.Body, []byte(subPrompt)) && !isParent(r)
			}
			llm.On(func(r *mockllm.Request) bool { return isSub(r) && r.HasToolResult(subCall) }, mockllm.Reply{Text: subFinal})
			llm.Once(func(r *mockllm.Request) bool { return isSub(r) && strings.Contains(r.LastUserText(), subPrompt) }, mockllm.Reply{
				ToolCalls: []mockllm.ToolCall{{ID: subCall, Name: "Bash", Args: `{"command":"echo ` + tag + `-sub-ok","description":"contract test"}`}},
			})
			llm.On(func(r *mockllm.Request) bool { return r.Stream && isParent(r) && r.HasToolResult(parentCall) }, mockllm.Reply{Text: "parent done " + tag})
			llm.Once(func(r *mockllm.Request) bool { return r.Stream && strings.Contains(r.LastUserText(), tag+"-go") }, mockllm.Reply{
				ToolCalls: []mockllm.ToolCall{{ID: parentCall, Name: "Task", Args: taskArgs}},
			})

			tid := str(ctThread(t, c, map[string]any{"model": parent})["id"])
			ws := wsDial(t, "/ws/threads")
			evs := turnEvents(t, ws, generate(t, ws, tid, parent, tag+"-go"), tid)
			if indexOf(evs, 0, isType("generation_completed")) < 0 {
				t.Fatalf("%s: turn did not complete; types %v", label, evTypes(evs))
			}
			var sub []mockllm.Request
			for _, r := range llm.Requests() {
				if isSub(&r) {
					sub = append(sub, r)
				}
			}
			lines = append(lines, fmt.Sprintf("%s subagent requests=%d", label, len(sub)))
			for i := range sub {
				lines = append(lines, aihubmixRequestLines(fmt.Sprintf("%s req%d", label, i), &sub[i], tag)...)
			}
			parentFollow := false
			for _, r := range llm.Requests() {
				if r.Stream && isParent(&r) && r.HasToolResult(parentCall) && bytes.Contains(r.Body, []byte(subFinal)) {
					parentFollow = true
				}
			}
			msgs := c.get("/api/threads/" + esc(tid) + "/messages").Want(200).Arr()
			lines = append(lines, fmt.Sprintf("%s parent result carries subagent text=%v rows=%d", label, parentFollow, len(msgs)))
		}
	}

	// A manual compaction on a thread whose model (the summary model) is the
	// catalog's responses model: getAIModel's object summarises.
	llm := ctLLM(t)
	model := b6Provider(t, c, "aihubmix", llm.URL+"/v1/", "ct-gpt-r", nil)
	b6WindowModel(t, c, model, 200000)
	tid := str(ctThread(t, c, map[string]any{"model": model})["id"])
	ws := wsDial(t, "/ws/threads")
	isSummary := func(q *mockllm.Request) bool {
		return q.Stream && strings.Contains(q.LastUserText(), "full conversation to compact")
	}
	for i := 0; i < 3; i++ {
		text := fmt.Sprintf("ct-ahadm-seed-%d hello", i) + c5Pad
		llm.Once(func(q *mockllm.Request) bool {
			return q.Stream && !isSummary(q) && strings.Contains(q.LastUserText(), text)
		},
			mockllm.Reply{Text: fmt.Sprintf("ct-ahadm-reply-%d", i) + c5Pad})
		evs := turnEvents(t, ws, generate(t, ws, tid, model, text), tid)
		if indexOf(evs, 0, isType("generation_completed")) < 0 {
			t.Fatalf("seed %d did not complete; types %v", i, evTypes(evs))
		}
	}
	llm.Once(isSummary, mockllm.Reply{Text: "## ct-ahadm-summary"})
	mark := ws.mark()
	ans := c.post("/api/threads/"+esc(tid)+"/compact", map[string]any{}).Want(200).Obj()
	ws.waitFor(mark, 30*time.Second, "context_compacted", func(m map[string]any) bool {
		return m["type"] == "context_compacted" && dig(m, "data", "threadId") == tid
	})
	lines = append(lines, fmt.Sprintf("compact answer success=%v compactedCount=%v error=%v", ans["success"], ans["compactedCount"], ans["error"]))
	var sums []mockllm.Request
	for _, q := range llm.Requests() {
		if isSummary(&q) {
			sums = append(sums, q)
		}
	}
	lines = append(lines, fmt.Sprintf("compact summary requests=%d", len(sums)))
	for i := range sums {
		lines = append(lines, aihubmixRequestLines(fmt.Sprintf("compact summary req%d", i), &sums[i], "")...)
	}
	goldenCompare(t, "aihubmix-admission.golden.txt", lines)

	if b24HasLog(t) {
		log := b24Log(t)[from:]
		inGo := strings.Count(log, "] runs in Go")
		// Go's Task run and executeAgent's fallback each log a blocker: count subagents.
		kept := map[string]bool{}
		for _, m := range regexp.MustCompile(`\[Subagent ([^\]]+)\] runs in Node: provider-type:aihubmix`).FindAllStringSubmatch(log, -1) {
			kept[m[1]] = true
		}
		lent := strings.Count(log, "[compactcallback] thread "+tid+":")
		goCompacts := strings.Count(log, "[ManualCompact] thread "+tid+": Go compacts")
		off := os.Getenv("ALMA_NODE_AIHUBMIX_ADMISSION") == "1" || os.Getenv("ALMA_NODE_MODEL_ADMISSION") == "1"
		wantGo := ctServer() == "go" && !off
		t.Logf("subagents run in Go: %d, in Node (provider-type:aihubmix): %d; Go compactions: %d, summary calls lent to Node: %d", inGo, len(kept), goCompacts, lent)
		if wantGo && (inGo != runs || len(kept) != 0 || goCompacts != 1 || lent != 0) {
			t.Errorf("go mode: %d of %d subagents ran in Go, %d kept in Node by provider type; %d Go compactions, %d summary calls lent to Node", inGo, runs, len(kept), goCompacts, lent)
		}
		if !wantGo && inGo != 0 {
			t.Errorf("%d subagents ran in Go with the admission off", inGo)
		}
		if ctServer() == "go" && off && (len(kept) != runs || lent != 1) {
			t.Errorf("kill switch: %d of %d subagents kept in Node by provider-type:aihubmix, %d summary calls lent to Node (want 1)", len(kept), runs, lent)
		}
	}
}

// aihubmixRequestLines: an aihubmix request on the wire (Chat Completions
// or Responses), minus the run's own tag.
func aihubmixRequestLines(label string, r *mockllm.Request, tag string) []string {
	keys := make([]string, 0, len(r.JSON))
	for k := range r.JSON {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := []string{label + " path=" + r.Path + " keys=" + strings.Join(keys, ",")}
	var hs []string
	for _, h := range []string{"authorization", "app-code", "anthropic-beta", "content-type"} {
		if v := r.Header.Get(h); v != "" {
			hs = append(hs, h+"="+v)
		}
	}
	out = append(out, label+" headers "+strings.Join(hs, " "))
	for _, k := range keys {
		switch k {
		case "messages", "input", "tools", "instructions":
			continue
		}
		v := string(mustJSON(r.JSON[k]))
		if tag != "" {
			v = strings.ReplaceAll(v, tag, "TAG")
		}
		out = append(out, label+" "+k+"="+v)
	}
	var items []string
	for _, field := range []string{"messages", "input"} {
		ms, ok := r.JSON[field].([]any)
		if !ok {
			continue
		}
		for _, m := range ms {
			mm, _ := m.(map[string]any)
			item := str(mm["role"])
			if item == "" {
				item = str(mm["type"])
			}
			switch content := mm["content"].(type) {
			case string:
				item += "(text)"
			case []any:
				var ps []string
				for _, p := range content {
					pm, _ := p.(map[string]any)
					ps = append(ps, str(pm["type"]))
				}
				item += "(" + strings.Join(ps, "+") + ")"
			}
			if tc, ok := mm["tool_calls"].([]any); ok {
				item += fmt.Sprintf("[tool_calls=%d]", len(tc))
			}
			items = append(items, item)
		}
	}
	out = append(out, label+" items "+strings.Join(items, " "))
	var tools []string
	if ts, ok := r.JSON["tools"].([]any); ok {
		for _, tl := range ts {
			tm, _ := tl.(map[string]any)
			name := str(tm["name"])
			if fn, ok := tm["function"].(map[string]any); ok {
				name = str(fn["name"])
			}
			tools = append(tools, name)
		}
	}
	sort.Strings(tools)
	out = append(out, label+" tools "+strings.Join(tools, ","))
	return out
}
