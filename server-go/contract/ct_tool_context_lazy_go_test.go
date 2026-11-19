//go:build contract

package contract

import (
	"os"
	"sort"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// go-bridge(tool-context-lazy): a Go turn no longer asks Node to open its
// tool contexts (subagent events, bash streaming) as it starts; Node opens
// them at the turn's first Node tool. A Task whose subagent runs Bash must
// still stream its subagent events to the client and end as in node mode
// (the golden is recorded there). In go mode the server log proves the
// runner left the open to Node ("contexts left to Node's first tool") and
// the first tool opened them; with ALMA_NODE_TOOL_CONTEXT_OPEN=1 Go opens
// them ("tool contexts opened by Go") and never leaves them.

func toolContextLazyInGo() bool {
	return b24Turns() && os.Getenv("ALMA_NODE_TOOL_CONTEXT_OPEN") != "1"
}

func TestCtToolContextLazyGo(t *testing.T) {
	c := newClient(t)
	llm := ctLLM(t)
	model := b5Provider(t, c, llm, "openai", nil, nil)
	logFrom := 0
	if b24HasLog(t) {
		logFrom = len(b24Log(t))
	}
	tag := uniq("ct-lazyctx")
	subPrompt := "SUBTASK " + tag
	parentCall, subCall := "call_lazy_task", "call_lazy_bash"
	subFinal := "SUBRESULT " + tag
	llm.On(func(r *mockllm.Request) bool {
		return r.Stream && r.HasToolResult(subCall) && strings.Contains(string(r.Body), subPrompt)
	}, mockllm.Reply{Text: subFinal})
	llm.Once(func(r *mockllm.Request) bool { return r.Stream && strings.Contains(r.LastUserText(), subPrompt) }, mockllm.Reply{
		ToolCalls: []mockllm.ToolCall{{ID: subCall, Name: "Bash", Args: `{"command":"echo lazy-sub-ok","description":"contract test"}`}},
	})
	llm.On(func(r *mockllm.Request) bool { return r.Stream && r.HasToolResult(parentCall) }, mockllm.Reply{Text: "parent done"})
	llm.Once(func(r *mockllm.Request) bool { return r.Stream && strings.Contains(r.LastUserText(), tag+"-go") }, mockllm.Reply{
		ToolCalls: []mockllm.ToolCall{{ID: parentCall, Name: "Task", Args: `{"description":"lazy subtask","prompt":"` + subPrompt + `","subagent_type":"general-purpose","model":"` + model + `"}`}},
	})

	tid := str(ctThread(t, c, map[string]any{"model": model})["id"])
	ws := wsDial(t, "/ws/threads")
	mark := generate(t, ws, tid, model, tag+"-go")
	evs := turnEvents(t, ws, mark, tid)

	var lines []string
	end := "none"
	for _, ty := range []string{"generation_completed", "generation_error", "generation_stopped"} {
		if indexOf(evs, 0, isType(ty)) >= 0 {
			end = ty
		}
	}
	lines = append(lines, "turn ended "+end)
	seen := map[string]bool{}
	for _, m := range ws.since(mark) {
		if ty := str(m["type"]); strings.HasPrefix(ty, "subagent_") && strings.Contains(string(mustJSON(m)), tid) {
			seen[ty] = true
		}
	}
	var types []string
	for ty := range seen {
		types = append(types, ty)
	}
	sort.Strings(types)
	lines = append(lines, "subagent events "+strings.Join(types, ","))
	msgs := c.get("/api/threads/" + esc(tid) + "/messages").Want(200).Arr()
	lines = append(lines, "rows "+itoa(len(msgs)))
	if len(msgs) == 3 {
		sub, _ := msgs[2].(map[string]any)
		lines = append(lines, "parent text "+boolStr(strings.Contains(assistantText(msgs[1]), "parent done")))
		lines = append(lines, "subagent row "+boolStr(strings.Contains(str(sub["id"]), "subagent-"))+" final "+boolStr(strings.Contains(assistantText(sub), subFinal)))
		lines = append(lines, "subagent bash output "+boolStr(strings.Contains(string(mustJSON(sub)), "lazy-sub-ok")))
	}
	goldenCompare(t, "tool-context-lazy-go.golden.txt", lines)

	if !b24HasLog(t) {
		return
	}
	all := b24Log(t)[logFrom:]
	left := strings.Contains(all, "contexts left to Node's first tool")
	byGo := strings.Contains(all, "tool contexts opened by Go")
	if b24Turns() {
		if left != toolContextLazyInGo() || byGo == toolContextLazyInGo() {
			t.Fatalf("log: left to Node=%v, opened by Go=%v; lazy in Go=%v", left, byGo, toolContextLazyInGo())
		}
		if toolContextLazyInGo() && !strings.Contains(all, "tool contexts opened at first tool") {
			t.Fatal("lazy: no Node tool opened the contexts")
		}
	} else if left {
		t.Fatal("a non-Go turn left its contexts to Node")
	}
}
