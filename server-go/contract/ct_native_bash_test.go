//go:build contract

package contract

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// TestCtNativeBash: Bash (foreground, failing, background), BashOutput and
// KillShell give the model the same results whichever runs them — Node's
// tools (node mode) or the Go turn's native ones (go mode). The commands are
// ones the approval gate waves through, so no prompt is involved.
func TestCtNativeBash(t *testing.T) {
	c := newClient(t)
	dir := t.TempDir()
	wsp := ctWorkspace(t, c, dir)
	llm := ctLLM(t)
	_, model := ctProvider(t, c, llm, "custom")
	tid := str(ctThread(t, c, map[string]any{"model": model, "workspaceId": str(wsp["id"])})["id"])
	ws := wsDial(t, "/ws/threads")

	calls := []mockllm.ToolCall{
		{ID: "call_nb_printf", Name: "Bash", Args: `{"command":"printf 'a\\nb\\n'","description":"print"}`},
		{ID: "call_nb_pwd", Name: "Bash", Args: `{"command":"pwd","description":"where","timeout":20000}`},
		{ID: "call_nb_fail", Name: "Bash", Args: `{"command":"cat ./no-such-file","description":"fail"}`},
		{ID: "call_nb_bg", Name: "Bash", Args: `{"command":"echo bg","description":"bg","run_in_background":true}`},
		{ID: "call_nb_out_missing", Name: "BashOutput", Args: `{"bash_id":"no-such-shell","block":false}`},
		{ID: "call_nb_kill_missing", Name: "KillShell", Args: `{"shell_id":"no-such-shell"}`},
	}
	last := calls[len(calls)-1].ID
	var load []mockllm.ToolCall
	for _, n := range []string{"Bash", "BashOutput", "KillShell"} {
		load = append(load, mockllm.ToolCall{ID: "call_nb_load_" + n, Name: n, Args: `{}`})
	}
	loaded := load[len(load)-1].ID
	llm.On(func(r *mockllm.Request) bool { return r.Stream && r.HasToolResult(last) }, mockllm.Reply{Text: "native bash done"})
	llm.Once(func(r *mockllm.Request) bool {
		return r.Stream && r.HasToolResult(loaded) && !r.HasToolResult(last)
	}, mockllm.Reply{ToolCalls: calls})
	llm.Once(func(r *mockllm.Request) bool {
		return r.Stream && strings.Contains(r.LastUserText(), "ct-native-bash") && !r.HasToolResult(loaded)
	}, mockllm.Reply{ToolCalls: load})
	evs := turnEvents(t, ws, generate(t, ws, tid, model, "ct-native-bash go"), tid)

	var follow *mockllm.Request
	for _, r := range llm.RequestsOf(mockllm.KindChat) {
		if r.Stream && r.HasToolResult(last) {
			r := r
			follow = &r
		}
	}
	if follow == nil {
		t.Fatalf("no follow-up request with the tool results; types %v", evTypes(evs))
	}
	results := map[string]string{}
	var body any
	if err := json.Unmarshal(follow.Body, &body); err != nil {
		t.Fatal(err)
	}
	var walk func(v any)
	walk = func(v any) {
		switch x := v.(type) {
		case map[string]any:
			if id, ok := x["tool_call_id"].(string); ok {
				switch cv := x["content"].(type) {
				case string:
					results[id] = cv
				default:
					b, _ := json.Marshal(cv)
					results[id] = string(b)
				}
			}
			for _, e := range x {
				walk(e)
			}
		case []any:
			for _, e := range x {
				walk(e)
			}
		}
	}
	walk(body)

	want := map[string]string{
		"call_nb_printf":       `{"stdout":"a\nb\n","stderr":"","stdoutComplete":true,"stderrComplete":true,"exitCode":0,"durationMs":*,"timedOut":false,"cwd":"*","background":false}`,
		"call_nb_pwd":          `{"stdout":"*\n","stderr":"","stdoutComplete":true,"stderrComplete":true,"exitCode":0,"durationMs":*,"timedOut":false,"cwd":"*","background":false}`,
		"call_nb_fail":         `{"stdout":"","stderr":"*no-such-file*","stdoutComplete":true,"stderrComplete":true,"exitCode":1,"durationMs":*,"timedOut":false,"cwd":"*","background":false}`,
		"call_nb_bg":           `{"bash_id":"*","command":"echo bg","description":"bg","background":true,"startedAt":"*","status":"running","completed":false,"notice":"Started in the background — it is RUNNING and has NOT finished.*"}`,
		"call_nb_out_missing":  "*no-such-shell not found*",
		"call_nb_kill_missing": "*",
	}
	for _, call := range calls {
		got, ok := results[call.ID]
		if !ok {
			t.Errorf("%s: no tool result in the follow-up request", call.ID)
			continue
		}
		t.Logf("%s => %s", call.ID, got)
		if w := want[call.ID]; !ctWildMatch(w, got) {
			t.Errorf("%s:\n got %s\nwant %s", call.ID, got, w)
		}
	}
	if got := results["call_nb_pwd"]; !strings.Contains(got, `"cwd":"`+dir) && !strings.Contains(got, "/private"+dir) {
		t.Errorf("pwd ran outside the workspace %s: %s", dir, got)
	}
}
