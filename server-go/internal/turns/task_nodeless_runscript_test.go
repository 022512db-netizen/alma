package turns

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/ai/openaicompat"
	"github.com/yetone/alma/server-go/ai/provider"
	"github.com/yetone/alma/server-go/internal/nodebridge"
	"github.com/yetone/alma/server-go/internal/ptchost"
	"github.com/yetone/alma/server-go/internal/toolapproval"
)

// nodeLessRunScriptTaskTurn: a Node-less turn whose run_script is Go's
// (G33), with a Task whose run calls run_script once, then answers.
func nodeLessRunScriptTaskTurn(t *testing.T) (*turn, *fakeBunHost, *toolapproval.Dispatcher, *llm) {
	t.Helper()
	t.Setenv("ALMA_TOOL_APPROVAL", "ask")
	env := &TaskTemplateEnv{MaxSteps: 10, PTC: true}
	tr, _ := nodeLessTaskTurn(t, env)
	l := &llm{script: []func(http.ResponseWriter, http.Flusher){
		sse(chunk(`{"role":"assistant","tool_calls":[{"index":0,"id":"call_rs","type":"function","function":{"name":"run_script","arguments":"{\"description\":\"Print one\",\"code\":\"console.log(1)\"}"}}]}`, ""), chunk(`{}`, "tool_calls")),
		sse(chunk(`{"role":"assistant","content":"all done"}`, ""), chunk(`{}`, "stop"), usageChunk)}}
	srv := httptest.NewServer(http.HandlerFunc(l.handler))
	t.Cleanup(srv.Close)
	tr.r.SubagentModel = func(*SubagentRequest) (provider.LanguageModel, error) {
		return openaicompat.New(openaicompat.Settings{Name: "test", BaseURL: srv.URL, APIKey: "k", Fetch: srv.Client().Do, IncludeUsage: true}).ChatModel("m"), nil
	}
	fb := &fakeBunHost{}
	d := &toolapproval.Dispatcher{}
	tr.r.Bridge = ptcNoNode{noNodeBridge{t}}
	tr.r.Approvals = d
	tr.r.Bun = func() BunHost { return fb }
	tr.r.PTC = ptchost.New(func() string { return "" }, "s", nil)
	tr.p.OverflowDir = t.TempDir()
	nt := tr.p.NativeTools
	nt.TurnMCPDirect = nodebridge.TurnMCPDirect{TimeoutMs: 60000, LongTimeoutMs: 600000, MaxTimeoutMs: 600000}
	src := "chat"
	nt.RunScript = &nodebridge.TurnNativeRunScript{Source: &src,
		PTC: &nodebridge.TurnNativePTC{Preamble: "// pre", APIBaseURL: "http://localhost:23005", AlmaBin: "/b/alma", WorkingDirectory: nt.Root}}
	tr.p.Tools = append(tr.p.Tools, nodebridge.TurnTool{Name: "run_script", Native: &nodebridge.TurnNativeTool{Kind: "run_script", SafetyMode: "compact"}})
	return tr, fb, d, l
}

// G33d: a Node-less turn's Task whose set holds run_script runs in Go, the
// script included (Go's sandbox setup, Go's session, the turn's approval).
func TestNodeLessTaskRunScript(t *testing.T) {
	if !localBridgeInGo() {
		t.Skip("Node-less turns are off here")
	}
	tr, fb, d, l := nodeLessRunScriptTaskTurn(t)
	reqs := answer(t, d, true)
	out, err := tr.nativeTask(context.Background(), localTaskBridge{tr}, tr.r.Tasks, nodeLessTaskInput("statusline-setup"), "call1")
	if err != nil {
		t.Fatalf("task: %v", err)
	}
	if ans := jsText(out); !strings.Contains(ans, `"status":"completed"`) || !strings.Contains(ans, `"result":"all done"`) {
		t.Fatalf("answer %s", ans)
	}
	select {
	case req := <-reqs:
		if req.Val("source") != "ptc" {
			t.Errorf("card source %v", req.Val("source"))
		}
	default:
	}
	if len(fb.got) != 1 {
		l.mu.Lock()
		for i, b := range l.bodies {
			t.Logf("request %d: %s", i, b)
		}
		l.mu.Unlock()
		t.Fatalf("%d sandbox runs", len(fb.got))
	}
	c := fb.got[0]
	if !strings.HasPrefix(c.Code, "// pre\n") || c.WorkDir != tr.p.NativeTools.Root || c.Env["ALMA_API_URL"] != "http://localhost:23005" ||
		!strings.HasPrefix(c.Env["ALMA_PTC_SESSION"], "ptc-") {
		t.Fatalf("sandbox %+v", c)
	}
	if tr.shellOpen {
		t.Error("Node's tool shell opened")
	}
}

// Without the turn's own run_script in Go, or with the switch, the Task
// still falls back whole before anything is written.
func TestNodeLessTaskRunScriptFallsBack(t *testing.T) {
	if !localBridgeInGo() {
		t.Skip("Node-less turns are off here")
	}
	cases := []struct {
		name string
		mod  func(*testing.T, *turn)
	}{
		{name: "Node's setup", mod: func(_ *testing.T, tr *turn) { tr.p.NativeTools.RunScript.PTC = nil }},
		{name: "no session host", mod: func(_ *testing.T, tr *turn) { tr.r.PTC = nil }},
		{name: "not native in the turn", mod: func(_ *testing.T, tr *turn) { tr.p.Tools = tr.p.Tools[:len(tr.p.Tools)-1] }},
		{name: "switch", mod: func(t *testing.T, _ *turn) { t.Setenv("ALMA_NODE_NODELESS_SUB_RUN_SCRIPT", "1") }},
		{name: "turn switch", mod: func(t *testing.T, _ *turn) { t.Setenv("ALMA_NODE_NODELESS_RUN_SCRIPT", "1") }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			tr, fb, _, _ := nodeLessRunScriptTaskTurn(t)
			c.mod(t, tr)
			if _, err := tr.nativeTask(context.Background(), localTaskBridge{tr}, tr.r.Tasks, nodeLessTaskInput("statusline-setup"), "call1"); !errors.Is(err, errNativeFallback) {
				t.Fatalf("err %v, want the fallback", err)
			}
			if l := tr.r.Tasks.List(); l != "[]" {
				t.Errorf("records written: %s", l)
			}
			if len(fb.got) != 0 {
				t.Error("the sandbox ran")
			}
		})
	}
}
