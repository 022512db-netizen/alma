//go:build contract

package contract

import (
	"bytes"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// go-bridge(taskresolve): a Task call's inputs resolve the same whether
// Node resolves them (node mode, or ALMA_NODE_TASK_RESOLVE=1) or Go does:
// an unknown agent_id and an explicit model that does not exist fail the
// tool with the same text, an explicit model that exists runs, and a
// managed agent pinned to a model runs on its pin whatever model the
// caller asks for.
func TestCtTaskResolve(t *testing.T) {
	c := newClient(t)
	llm := ctLLM(t)
	_, model := ctProvider(t, c, llm, "custom")
	pinned := uniq("ct-pinned-agent")
	ctPatchSettingsUndo(t, c, map[string]any{"agents": map[string]any{"profiles": []any{
		map[string]any{"id": pinned, "name": "CT Pinned", "executionMode": "general-purpose", "model": "  " + model + " "},
	}}})

	const modelHelp = ` is not available. Use "providerId:modelId" with a configured provider/model, or omit the model to inherit the conversation model.`
	for _, tc := range []struct {
		name, args, errText string
	}{
		{name: "unknown agent", args: `"agent_id":"ct-no-such-agent"`, errText: `Managed agent "ct-no-such-agent" is unavailable or disabled.`},
		{name: "missing model", args: `"subagent_type":"general-purpose","model":"ct-missing-provider:nope"`,
			errText: `Model "ct-missing-provider:nope"` + modelHelp},
		{name: "no colon", args: `"subagent_type":"general-purpose","model":"gpt-ct-nope"`, errText: `Model "gpt-ct-nope"` + modelHelp},
		{name: "explicit model", args: `"subagent_type":"general-purpose","model":"` + model + `"`},
		{name: "pin ignores request", args: `"agent_id":"` + pinned + `","model":"ct-missing-provider:nope"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tag := uniq("ct-taskres")
			subPrompt := "SUBTASK " + tag
			parentCall := "call_parent_taskres"
			llm.On(func(r *mockllm.Request) bool { return r.Stream && strings.Contains(r.LastUserText(), subPrompt) }, mockllm.Reply{Text: "SUBRESULT " + tag})
			llm.On(func(r *mockllm.Request) bool {
				return r.Stream && r.HasToolResult(parentCall) && strings.Contains(string(r.Body), tag)
			}, mockllm.Reply{Text: "parent done " + tag})
			llm.Once(func(r *mockllm.Request) bool { return r.Stream && strings.Contains(r.LastUserText(), tag+"-go") }, mockllm.Reply{
				ToolCalls: []mockllm.ToolCall{{ID: parentCall, Name: "Task", Args: `{"description":"contract subtask","prompt":"` + subPrompt + `",` + tc.args + `}`}},
			})
			tid := str(ctThread(t, c, map[string]any{"model": model})["id"])
			ws := wsDial(t, "/ws/threads")
			evs := turnEvents(t, ws, generate(t, ws, tid, model, tag+"-go"), tid)
			if indexOf(evs, 0, isType("generation_completed")) < 0 {
				t.Fatalf("turn did not complete; types %v", evTypes(evs))
			}
			var sub, follow *mockllm.Request
			for _, r := range llm.RequestsOf(mockllm.KindChat) {
				r := r
				if !r.Stream {
					continue
				}
				if strings.Contains(r.LastUserText(), subPrompt) {
					sub = &r
				} else if r.HasToolResult(parentCall) && strings.Contains(string(r.Body), tag) {
					follow = &r
				}
			}
			if follow == nil {
				t.Fatalf("the tool result never reached the model")
			}
			// The tool result is a JSON string inside the request body
			// (possibly encoded twice): compare with the escapes removed.
			body := string(bytes.ReplaceAll(follow.Body, []byte(`\`), nil))
			if tc.errText != "" {
				if sub != nil {
					t.Errorf("a subagent ran for a call that should fail")
				}
				if !strings.Contains(body, tc.errText) {
					i := strings.Index(body, parentCall)
					t.Errorf("tool result lacks %q; body near the result: %s", tc.errText, body[max(0, i-50):min(len(body), i+600)])
				}
				return
			}
			if sub == nil {
				t.Fatalf("no subagent request")
			}
			if want := strings.TrimPrefix(model, model[:strings.IndexByte(model, ':')+1]); sub.Model != want {
				t.Errorf("subagent ran on %q, want %q", sub.Model, want)
			}
			if !strings.Contains(body, "SUBRESULT "+tag) {
				t.Errorf("tool result lacks the subagent's answer")
			}
			if strings.Contains(body, " is not available. Use ") {
				t.Errorf("the pin's model was checked: %s", body)
			}
		})
	}
}
