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

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// go-bridge(google admission): a Task subagent on a google provider runs its
// model loop in Go. Node builds a preferred (pinned) model with ai-model.ts's
// getRawAIModel, whose fetch retries a rejected thinkingBudget as
// thinkingLevel, and the inherited parent model with server.ts's getAIModel,
// whose fetch does not; Go wraps its fetch only for the first
// (googleThinkingLevelFallback). contract/testdata/google-admission.golden.txt
// is recorded in node mode:
//
//	CT_UPDATE_GOLDEN=1 CT_RUN=TestGoogleAdmissionSubagent sh scripts/contract.sh node
//	CT_RUN=TestGoogleAdmissionSubagent sh scripts/contract.sh go
//	ALMA_NODE_GOOGLE_ADMISSION=1 CT_RUN=TestGoogleAdmissionSubagent sh scripts/contract.sh go
//
// Three variants: the Task names the model; the parent runs on it (the
// subagent inherits it); an agent profile pins it with a reasoning effort,
// so the subagent's first request carries a thinkingBudget that the mock
// rejects with Google's "Thinking budget is not supported" 400 — the
// fallback resends it with thinkingLevel.
func TestGoogleAdmissionSubagent(t *testing.T) {
	c := newClient(t)
	from := 0
	if b24HasLog(t) {
		from = len(b24Log(t))
	}
	var lines []string
	runs := 0
	for _, variant := range []string{"pinned", "inherited", "agent-effort"} {
		runs++
		llm := ctLLM(t)
		typed := b6Provider(t, c, "google", llm.URL+"/v1beta", "mock-google", nil)
		if variant == "agent-effort" {
			id, model, _ := strings.Cut(typed, ":")
			entry := map[string]any{"id": model, "capabilityOverrides": map[string]any{"functionCalling": true, "reasoning": true}}
			c.put("/api/providers/"+esc(id)+"/models", map[string]any{"models": []string{model}, "availableModels": []any{entry}}).Want(200)
		}
		parent := typed
		if variant != "inherited" {
			parent = b5Provider(t, c, llm, "custom", map[string]any{"apiFormat": "openai-chat"}, nil)
		}
		tag := uniq("ct-gadm")
		subPrompt := "SUBTASK " + tag
		taskArgs := `{"description":"contract subtask","prompt":"` + subPrompt + `","subagent_type":"general-purpose"`
		switch variant {
		case "pinned":
			taskArgs += `,"model":"` + typed + `"`
		case "agent-effort":
			agentID := "ct-google-effort"
			ctPatchSettingsUndo(t, c, map[string]any{"agents": map[string]any{
				"enabled": true, "subagents": true,
				"profiles": []any{map[string]any{
					"id": agentID, "name": "CT Google Effort", "executionMode": "general-purpose", "enabled": true,
					"prompt": "Contract agent.", "model": typed, "reasoningEffort": "high",
				}},
			}})
			taskArgs += `,"agent_id":"` + agentID + `"`
		}
		taskArgs += `}`
		parentCall, subCall := "call_parent_task", "call_sub_bash"
		subFinal := "SUBRESULT " + tag
		isParent := func(r *mockllm.Request) bool { return bytes.Contains(r.Body, []byte(tag+"-go")) }
		isSub := func(r *mockllm.Request) bool {
			return r.Stream && bytes.Contains(r.Body, []byte(subPrompt)) && !isParent(r)
		}
		hasResult := func(r *mockllm.Request) bool {
			return bytes.Contains(r.Body, []byte(`"functionResponse"`)) || bytes.Contains(r.Body, []byte(`"tool"`))
		}
		if variant == "agent-effort" {
			llm.Once(func(r *mockllm.Request) bool { return isSub(r) && bytes.Contains(r.Body, []byte(`"thinkingBudget"`)) }, mockllm.Reply{
				Status: 400, ErrorMessage: "Thinking budget is not supported for this model. Use thinking level instead.",
			})
		}
		llm.On(func(r *mockllm.Request) bool { return isSub(r) && hasResult(r) }, mockllm.Reply{Text: subFinal})
		llm.Once(func(r *mockllm.Request) bool { return isSub(r) && strings.Contains(r.LastUserText(), subPrompt) }, mockllm.Reply{
			ToolCalls: []mockllm.ToolCall{{ID: subCall, Name: "Bash", Args: `{"command":"echo ` + tag + `-sub-ok","description":"contract test"}`}},
		})
		llm.On(func(r *mockllm.Request) bool { return r.Stream && isParent(r) && hasResult(r) }, mockllm.Reply{Text: "parent done " + tag})
		llm.Once(func(r *mockllm.Request) bool { return r.Stream && strings.Contains(r.LastUserText(), tag+"-go") }, mockllm.Reply{
			ToolCalls: []mockllm.ToolCall{{ID: parentCall, Name: "Task", Args: taskArgs}},
		})

		tid := str(ctThread(t, c, map[string]any{"model": parent})["id"])
		ws := wsDial(t, "/ws/threads")
		evs := turnEvents(t, ws, generate(t, ws, tid, parent, tag+"-go"), tid)
		if indexOf(evs, 0, isType("generation_completed")) < 0 {
			t.Fatalf("%s: turn did not complete; types %v", variant, evTypes(evs))
		}
		var sub []mockllm.Request
		for _, r := range llm.RequestsOf(mockllm.KindGoogle) {
			if isSub(&r) {
				sub = append(sub, r)
			}
		}
		lines = append(lines, fmt.Sprintf("%s subagent requests=%d", variant, len(sub)))
		for i := range sub {
			lines = append(lines, googleRequestLines(fmt.Sprintf("%s req%d", variant, i), &sub[i], tag)...)
		}
		parentFollow := false
		for _, r := range llm.Requests() {
			if r.Stream && isParent(&r) && hasResult(&r) && bytes.Contains(r.Body, []byte(subFinal)) {
				parentFollow = true
			}
		}
		msgs := c.get("/api/threads/" + esc(tid) + "/messages").Want(200).Arr()
		lines = append(lines, fmt.Sprintf("%s parent result carries subagent text=%v rows=%d", variant, parentFollow, len(msgs)))
	}
	goldenCompare(t, "google-admission.golden.txt", lines)

	if b24HasLog(t) {
		log := b24Log(t)[from:]
		inGo := strings.Count(log, "] runs in Go")
		// Go's Task run and executeAgent's fallback each log a blocker: count subagents.
		kept := map[string]bool{}
		for _, m := range regexp.MustCompile(`\[Subagent ([^\]]+)\] runs in Node: provider-type:google`).FindAllStringSubmatch(log, -1) {
			kept[m[1]] = true
		}
		inNode := len(kept)
		off := os.Getenv("ALMA_NODE_GOOGLE_ADMISSION") == "1" || os.Getenv("ALMA_NODE_MODEL_ADMISSION") == "1"
		wantGo := ctServer() == "go" && !off
		t.Logf("subagents run in Go: %d, in Node (provider-type:google): %d", inGo, inNode)
		if wantGo && (inGo != runs || inNode != 0) {
			t.Errorf("go mode: %d of %d subagents ran in Go, %d kept in Node by provider type", inGo, runs, inNode)
		}
		if !wantGo && inGo != 0 {
			t.Errorf("%d subagents ran in Go with the admission off", inGo)
		}
		if ctServer() == "go" && off && inNode != runs {
			t.Errorf("kill switch: %d of %d subagents kept in Node by provider-type:google", inNode, runs)
		}
	}
}

// googleRequestLines: what a generateContent request looks like on the
// wire, minus the run's own tag.
func googleRequestLines(label string, r *mockllm.Request, tag string) []string {
	keys := make([]string, 0, len(r.JSON))
	for k := range r.JSON {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := []string{label + " path=" + r.Path + " keys=" + strings.Join(keys, ",")}
	var hs []string
	for _, h := range []string{"x-goog-api-key", "authorization", "content-type"} {
		if v := r.Header.Get(h); v != "" {
			hs = append(hs, h+"="+v)
		}
	}
	out = append(out, label+" headers "+strings.Join(hs, " "))
	for _, k := range keys {
		switch k {
		case "contents", "tools", "systemInstruction":
			continue
		}
		out = append(out, label+" "+k+"="+strings.ReplaceAll(string(mustJSON(r.JSON[k])), tag, "TAG"))
	}
	var roles []string
	if cs, ok := r.JSON["contents"].([]any); ok {
		for _, cv := range cs {
			cm, _ := cv.(map[string]any)
			var ps []string
			if parts, ok := cm["parts"].([]any); ok {
				for _, p := range parts {
					pm, _ := p.(map[string]any)
					pk := make([]string, 0, len(pm))
					for k := range pm {
						pk = append(pk, k)
					}
					sort.Strings(pk)
					ps = append(ps, strings.Join(pk, "&"))
				}
			}
			roles = append(roles, str(cm["role"])+"("+strings.Join(ps, "+")+")")
		}
	}
	out = append(out, label+" contents "+strings.Join(roles, " "))
	var tools []string
	if ts, ok := r.JSON["tools"].([]any); ok {
		for _, tl := range ts {
			tm, _ := tl.(map[string]any)
			if fds, ok := tm["functionDeclarations"].([]any); ok {
				for _, fd := range fds {
					fm, _ := fd.(map[string]any)
					tools = append(tools, str(fm["name"]))
				}
			}
		}
	}
	sort.Strings(tools)
	out = append(out, label+" tools "+strings.Join(tools, ","))
	return out
}
