//go:build contract

package contract

import (
	"bytes"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// go-bridge(subagent): a Task call's built-in subagent runs its model loop in
// Go when Go turns are on (go-subagent-bridge.ts); its tools run in Node. The
// observable behaviour is the same in node and go modes: the subagent's own
// tool call reaches the model again with its result, and the subagent's final
// text is the parent's Task result.
func TestSubagentTaskTurn(t *testing.T) {
	c := newClient(t)
	for _, inherit := range []bool{false, true} {
		name := "pinned model"
		if inherit {
			name = "parent model"
		}
		t.Run(name, func(t *testing.T) {
			llm := ctLLM(t)
			model := b5Provider(t, c, llm, "openai", nil, nil)
			tag := uniq("ct-sub")
			subPrompt := "SUBTASK " + tag
			taskArgs := `{"description":"contract subtask","prompt":"` + subPrompt + `","subagent_type":"general-purpose"`
			if !inherit {
				taskArgs += `,"model":"` + model + `"`
			}
			taskArgs += `}`
			parentCall, subCall := "call_parent_task", "call_sub_bash"
			subFinal := "SUBRESULT " + tag

			// The subagent: one Bash call, then its final text.
			llm.On(func(r *mockllm.Request) bool {
				return r.Stream && r.HasToolResult(subCall) && bytes.Contains(r.Body, []byte(subPrompt))
			},
				mockllm.Reply{Text: subFinal})
			llm.Once(func(r *mockllm.Request) bool { return r.Stream && strings.Contains(r.LastUserText(), subPrompt) }, mockllm.Reply{
				ToolCalls: []mockllm.ToolCall{{ID: subCall, Name: "Bash", Args: `{"command":"echo ` + tag + `-sub-ok","description":"contract test"}`}},
			})
			// The parent: a Task call, then its answer.
			llm.On(func(r *mockllm.Request) bool { return r.Stream && r.HasToolResult(parentCall) }, mockllm.Reply{Text: "parent done " + tag})
			llm.Once(func(r *mockllm.Request) bool { return r.Stream && strings.Contains(r.LastUserText(), tag+"-go") }, mockllm.Reply{
				ToolCalls: []mockllm.ToolCall{{ID: parentCall, Name: "Task", Args: taskArgs}},
			})

			tid := str(ctThread(t, c, map[string]any{"model": model})["id"])
			ws := wsDial(t, "/ws/threads")
			evs := turnEvents(t, ws, generate(t, ws, tid, model, tag+"-go"), tid)
			if indexOf(evs, 0, isType("generation_completed")) < 0 {
				t.Fatalf("turn did not complete; types %v", evTypes(evs))
			}

			var subSecond, parentFollow *mockllm.Request
			reqs := llm.RequestsOf(mockllm.KindResponses)
			if len(reqs) == 0 {
				reqs = llm.RequestsOf(mockllm.KindChat)
			}
			for i := range reqs {
				r := &reqs[i]
				switch {
				case r.HasToolResult(subCall) && bytes.Contains(r.Body, []byte(subPrompt)):
					subSecond = r
				case r.HasToolResult(parentCall):
					parentFollow = r
				}
			}
			if subSecond == nil || !bytes.Contains(subSecond.Body, []byte(tag+"-sub-ok")) {
				t.Fatalf("the subagent's Bash result did not reach the model: %v", subSecond != nil)
			}
			if parentFollow == nil || !bytes.Contains(parentFollow.Body, []byte(subFinal)) {
				t.Fatalf("the parent's Task result does not carry the subagent's text")
			}
			msgs := c.get("/api/threads/" + esc(tid) + "/messages").Want(200).Arr()
			// The parent's turn, and the subagent's own message row.
			if len(msgs) != 3 || !strings.Contains(assistantText(msgs[1]), "parent done "+tag) {
				t.Fatalf("persisted %d messages: %v", len(msgs), msgs)
			}
			sub, _ := msgs[2].(map[string]any)
			t.Logf("subagent row: id=%v message.id=%q role=%v parts=%d", sub["id"], dig(sub, "message", "id"), dig(sub, "message", "role"), len(dig(sub, "message", "parts").([]any)))
			if !strings.Contains(str(sub["id"]), "subagent-") || !strings.Contains(assistantText(sub), subFinal) {
				t.Fatalf("subagent row: %v", sub)
			}
		})
	}
}
