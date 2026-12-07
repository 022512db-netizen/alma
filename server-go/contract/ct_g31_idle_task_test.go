//go:build contract

package contract

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// G31: a Node-less turn's Task and run_script ran on /turn/task and
// /turn/ptc, which answer only for a turn Node bridges: the Task failed
// with "unknown turn". They run whole on Node's tool shell now: the
// subagent's answer comes back (Node wakes for it). Run alone, on a fresh
// lazy server:
//
//	ALMA_GO_LAZY_NODE=1 ALMA_CT_LAZY_FRESH=1 CT_RUN='^TestCtG31IdleTask$' sh server-go/scripts/contract.sh go
func TestCtG31IdleTask(t *testing.T) {
	logPath := os.Getenv("ALMA_CT_SERVER_LOG")
	if os.Getenv("ALMA_CT_SERVER") != "go" || os.Getenv("ALMA_GO_LAZY_NODE") != "1" || os.Getenv("ALMA_CT_LAZY_FRESH") != "1" || logPath == "" {
		t.Skip("idle Task: go mode, fresh lazy server")
	}
	c := newClient(t)
	llm := ctLLM(t)
	_, model := ctProvider(t, c, llm, "custom")
	ws := ctWorkspace(t, c, t.TempDir())
	tid := str(ctThread(t, c, map[string]any{"model": model, "workspaceId": ws["id"]})["id"])
	sock := wsDial(t, "/ws/threads")
	sock.waitFor(0, 10*time.Second, "generating_snapshot", isType("generating_snapshot"))
	sub := "ct-g31 SUBPROMPT"
	llm.On(func(r *mockllm.Request) bool { return r.Stream && strings.Contains(r.LastUserText(), sub) }, mockllm.Reply{Text: "ct-g31 sub answer"})
	llm.On(func(r *mockllm.Request) bool { return r.Stream && r.HasToolResult("call_ct_g31_task") }, mockllm.Reply{Text: "ct-g31 parent done"})
	llm.Once(tfStream("ct-g31 start"), mockllm.Reply{ToolCalls: []mockllm.ToolCall{{ID: "call_ct_g31_task", Name: "Task",
		Args: `{"description":"g31","prompt":"` + sub + `","subagent_type":"general-purpose","model":"` + model + `"}`}}})
	evs := turnEvents(t, sock, tfSend(sock, "generate_response", map[string]any{
		"threadId": tid, "model": model, "enabledMCPServerIds": []any{}, "tools": []any{"Task", "Bash", "Read"}, "userMessage": tfUser("ct-g31 start"),
	}), tid)
	if indexOf(evs, 0, isType("generation_completed")) < 0 {
		t.Fatalf("turn: types %v", evTypes(evs))
	}
	tfIdle(t, c, tid)
	var part map[string]any
	for _, m := range c.get("/api/threads/" + esc(tid) + "/messages").Want(200).Arr() {
		parts, _ := dig(m, "message", "parts").([]any)
		for _, p := range parts {
			if dig(p, "toolCallId") == "call_ct_g31_task" {
				part, _ = p.(map[string]any)
			}
		}
	}
	if part == nil || part["state"] != "output-available" || !strings.Contains(fmt.Sprint(part["output"]), "ct-g31 sub answer") {
		t.Fatalf("Task part %v", part)
	}
	if b, _ := os.ReadFile(logPath); strings.Contains(string(b), "unknown turn") {
		t.Error(`a bridge call said "unknown turn"`)
	}
}
