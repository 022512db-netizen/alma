//go:build contract

package contract

import (
	"bytes"
	"fmt"
	"os"
	"sort"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// go-bridge(model admission): a Task subagent whose model is a deepseek,
// openrouter, moonshot, volcengine, zai-coding-plan, kimi-coding-plan or
// ollama provider runs its model loop in Go (goModelAdmission admits the
// types Go's typedModel builds as both of Node's getAIModels do). The
// subagent's requests — path, body shape, auth headers — and the parent's
// Task result are the same in every mode; contract/testdata/
// model-admission.golden.txt is recorded in node mode:
//
//	CT_UPDATE_GOLDEN=1 CT_RUN=TestModelAdmissionSubagent sh scripts/contract.sh node
//	CT_RUN=TestModelAdmissionSubagent sh scripts/contract.sh go
//	ALMA_NODE_MODEL_ADMISSION=1 CT_RUN=TestModelAdmissionSubagent sh scripts/contract.sh go
//
// Two variants per type: the Task names the model (ai-model.ts's
// getAIModelByProviderId in Node), and the parent runs on it (the subagent
// inherits server.ts getAIModel's object).
func TestModelAdmissionSubagent(t *testing.T) {
	c := newClient(t)
	types := []struct {
		typ  string
		kind mockllm.Kind
	}{
		{"deepseek", mockllm.KindChat},
		{"openrouter", mockllm.KindChat},
		{"moonshot", mockllm.KindChat},
		{"volcengine", mockllm.KindChat},
		{"zai-coding-plan", mockllm.KindChat},
		{"kimi-coding-plan", mockllm.KindAnthropic},
		{"ollama", mockllm.KindChat},
	}
	from := 0
	if b24HasLog(t) {
		from = len(b24Log(t))
	}
	var lines []string
	runs := 0
	for _, tc := range types {
		for _, inherit := range []bool{false, true} {
			label := tc.typ + " pinned"
			if inherit {
				label = tc.typ + " inherited"
			}
			runs++
			llm := ctLLM(t)
			typed := b6Provider(t, c, tc.typ, llm.URL+"/v1", "mock-"+tc.typ, nil)
			parent := typed
			if !inherit {
				parent = b5Provider(t, c, llm, "custom", map[string]any{"apiFormat": "openai-chat"}, nil)
			}
			tag := uniq("ct-adm")
			subPrompt := "SUBTASK " + tag
			taskArgs := `{"description":"contract subtask","prompt":"` + subPrompt + `","subagent_type":"general-purpose"`
			if !inherit {
				taskArgs += `,"model":"` + typed + `"`
			}
			taskArgs += `}`
			parentCall, subCall := "call_parent_task", "call_sub_bash"
			subFinal := "SUBRESULT " + tag
			isSub := func(r *mockllm.Request) bool { return r.Stream && bytes.Contains(r.Body, []byte(subPrompt)) }
			llm.On(func(r *mockllm.Request) bool { return isSub(r) && r.HasToolResult(subCall) }, mockllm.Reply{Text: subFinal})
			llm.Once(func(r *mockllm.Request) bool { return r.Stream && strings.Contains(r.LastUserText(), subPrompt) }, mockllm.Reply{
				ToolCalls: []mockllm.ToolCall{{ID: subCall, Name: "Bash", Args: `{"command":"echo ` + tag + `-sub-ok","description":"contract test"}`}},
			})
			llm.On(func(r *mockllm.Request) bool { return r.Stream && r.HasToolResult(parentCall) }, mockllm.Reply{Text: "parent done " + tag})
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
			for _, r := range llm.RequestsOf(tc.kind) {
				if isSub(&r) && !bytes.Contains(r.Body, []byte(tag+"-go")) {
					sub = append(sub, r)
				}
			}
			lines = append(lines, fmt.Sprintf("%s subagent requests=%d", label, len(sub)))
			for i := range sub {
				lines = append(lines, admissionRequestLines(fmt.Sprintf("%s req%d", label, i), &sub[i], tag)...)
			}
			parentFollow := false
			for _, r := range llm.Requests() {
				if r.Stream && r.HasToolResult(parentCall) && bytes.Contains(r.Body, []byte(subFinal)) {
					parentFollow = true
				}
			}
			msgs := c.get("/api/threads/" + esc(tid) + "/messages").Want(200).Arr()
			lines = append(lines, fmt.Sprintf("%s parent result carries subagent text=%v rows=%d", label, parentFollow, len(msgs)))
		}
	}
	goldenCompare(t, "model-admission.golden.txt", lines)

	if b24HasLog(t) {
		log := b24Log(t)[from:]
		inGo := strings.Count(log, "] runs in Go")
		inNode := strings.Count(log, "] runs in Node: provider-type:")
		wantGo := ctServer() == "go" && os.Getenv("ALMA_NODE_MODEL_ADMISSION") != "1"
		t.Logf("subagents run in Go: %d, in Node (provider-type): %d", inGo, inNode)
		if wantGo && (inGo != runs || inNode != 0) {
			t.Errorf("go mode: %d of %d subagents ran in Go, %d kept in Node by provider type", inGo, runs, inNode)
		}
		if !wantGo && inGo != 0 {
			t.Errorf("%d subagents ran in Go with the admission off", inGo)
		}
	}
}

// admissionRequestLines: what a subagent request looks like on the wire,
// minus the run's own tag.
func admissionRequestLines(label string, r *mockllm.Request, tag string) []string {
	var out []string
	keys := make([]string, 0, len(r.JSON))
	for k := range r.JSON {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out = append(out, label+" path="+r.Path+" keys="+strings.Join(keys, ","))
	var hs []string
	for _, h := range []string{"authorization", "x-api-key", "anthropic-beta", "anthropic-version", "content-type", "app-code"} {
		if v := r.Header.Get(h); v != "" {
			hs = append(hs, h+"="+v)
		}
	}
	out = append(out, label+" headers "+strings.Join(hs, " "))
	for _, k := range keys {
		switch k {
		case "messages", "tools", "system":
			continue
		}
		out = append(out, label+" "+k+"="+strings.ReplaceAll(string(mustJSON(r.JSON[k])), tag, "TAG"))
	}
	var roles []string
	if ms, ok := r.JSON["messages"].([]any); ok {
		for _, m := range ms {
			mm, _ := m.(map[string]any)
			role := str(mm["role"])
			switch content := mm["content"].(type) {
			case string:
				role += "(text)"
			case []any:
				var ps []string
				for _, p := range content {
					pm, _ := p.(map[string]any)
					ps = append(ps, str(pm["type"]))
				}
				role += "(" + strings.Join(ps, "+") + ")"
			}
			if tc, ok := mm["tool_calls"].([]any); ok {
				role += fmt.Sprintf("[tool_calls=%d]", len(tc))
			}
			roles = append(roles, role)
		}
	}
	out = append(out, label+" messages "+strings.Join(roles, " "))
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
