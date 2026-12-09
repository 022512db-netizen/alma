package turns

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/alma/server-go/ai"
	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/ai/openaicompat"
	"github.com/yetone/alma/server-go/ai/provider"
	"github.com/yetone/alma/server-go/internal/nodebridge"
)

type subEvent struct {
	Type   string          `json:"type"`
	CallID string          `json:"callId"`
	Op     string          `json:"op"`
	Req    json.RawMessage `json:"req"`
	Text   string          `json:"text"`
	Error  json.RawMessage `json:"error"`
	Steps  struct {
		Count        int      `json:"count"`
		ToolNames    []string `json:"toolNames"`
		FinishReason string   `json:"finishReason"`
	} `json:"steps"`
	Deltas       []map[string]any `json:"deltas"`
	Message      json.RawMessage  `json:"message"`
	FinalMessage json.RawMessage  `json:"finalMessage"`
	Name         string           `json:"name"`
	State        string           `json:"state"`
	Output       any              `json:"output"`
}

// runSub posts a run and plays Node: it answers each call with answer.
func runSub(t *testing.T, l *llm, req map[string]any, answer func(op string, raw json.RawMessage) any) []subEvent {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(l.handler))
	t.Cleanup(srv.Close)
	r := &Runner{}
	r.Fetch = srv.Client().Do
	r.SubagentModel = func(*SubagentRequest) (provider.LanguageModel, error) {
		return openaicompat.New(openaicompat.Settings{Name: "test", BaseURL: srv.URL, APIKey: "k", Fetch: srv.Client().Do, IncludeUsage: true}).ChatModel("m"), nil
	}
	mux := http.NewServeMux()
	mux.HandleFunc(SubagentRunPath, r.ServeSubagent)
	mux.HandleFunc(SubagentReplyPath, r.ServeSubagentReply)
	gs := httptest.NewServer(mux)
	t.Cleanup(gs.Close)
	body, _ := json.Marshal(req)
	resp, err := http.Post(gs.URL+SubagentRunPath, "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out []subEvent
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 1<<20), 16<<20)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var ev subEvent
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			t.Fatalf("bad event %q: %v", line, err)
		}
		out = append(out, ev)
		if ev.Type == "call" {
			res, _ := json.Marshal(answer(ev.Op, ev.Req))
			rb, _ := json.Marshal(map[string]any{"runId": req["runId"], "callId": ev.CallID, "result": json.RawMessage(res)})
			go func() {
				r2, err := http.Post(gs.URL+SubagentReplyPath, "application/json", bytes.NewReader(rb))
				if err == nil {
					r2.Body.Close()
				}
			}()
		}
	}
	return out
}

func echoTool() map[string]any {
	return map[string]any{"name": "echo", "description": "echo", "inputSchema": map[string]any{"type": "object", "properties": map[string]any{"text": map[string]any{"type": "string"}}}}
}

func TestSubagentRun(t *testing.T) {
	l := &llm{script: []func(http.ResponseWriter, http.Flusher){
		sse(chunk(`{"role":"assistant","tool_calls":[{"index":0,"id":"call_1","type":"function","function":{"name":"echo","arguments":"{\"text\":\"hi\"}"}}]}`, ""),
			chunk(`{}`, "tool_calls"), usageChunk),
		sse(chunk(`{"role":"assistant","content":"all "}`, ""), chunk(`{"content":"done"}`, ""), chunk(`{}`, "stop"), usageChunk),
	}}
	var toolReq nodebridge.TurnToolRequest
	events := runSub(t, l, map[string]any{
		"runId": "r1", "threadId": "t1", "providerId": "p1", "modelId": "m", "systemPrompt": "be a subagent", "prompt": "do it",
		"tools": []any{echoTool()}, "maxSteps": 2, "progress": true, "deltaThreadId": "t1", "deltaMessageId": "m1",
	}, func(op string, raw json.RawMessage) any {
		switch op {
		case "validate":
			var v nodebridge.TurnValidateRequest
			_ = json.Unmarshal(raw, &v)
			return map[string]any{"success": true, "value": v.Input}
		case "tool":
			_ = json.Unmarshal(raw, &toolReq)
			return map[string]any{"output": "echoed hi"}
		}
		return map[string]any{}
	})
	if toolReq.ToolName != "echo" || toolReq.ToolCallID != "call_1" || !strings.Contains(string(toolReq.Input), `"hi"`) {
		t.Fatalf("tool call %+v", toolReq)
	}
	var end *subEvent
	var added, deltas, steps, settled int
	for i := range events {
		switch events[i].Type {
		case "end":
			end = &events[i]
		case "added":
			added++
		case "delta":
			deltas += len(events[i].Deltas)
		case "step":
			steps++
		case "tool":
			settled++
			if events[i].Name != "echo" || events[i].State != "output-available" || events[i].Output != "echoed hi" {
				t.Errorf("tool event %+v", events[i])
			}
		}
	}
	if end == nil || len(end.Error) > 0 {
		t.Fatalf("end %+v", end)
	}
	if end.Text != "all done" || end.Steps.Count != 2 || len(end.Steps.ToolNames) != 1 || end.Steps.FinishReason != "stop" {
		t.Fatalf("end %+v", end)
	}
	if added != 1 || deltas == 0 || steps != 2 || settled != 1 {
		t.Fatalf("added %d deltas %d steps %d settled %d", added, deltas, steps, settled)
	}
	if !strings.Contains(string(end.FinalMessage), `"text":"all done"`) {
		t.Fatalf("final message %s", end.FinalMessage)
	}
	// The last allowed step is the final report: no tool calls, the nudge.
	if len(l.bodies) != 2 || !strings.Contains(l.bodies[1], `"tool_choice":"none"`) || !strings.Contains(l.bodies[1], "You have reached the step limit") {
		t.Fatalf("second request %s", l.bodies[1])
	}
	if strings.Contains(l.bodies[0], "step limit") || !strings.Contains(l.bodies[0], "be a subagent") {
		t.Fatalf("first request %s", l.bodies[0])
	}
}

func TestSubagentToolErrorAndNoProgress(t *testing.T) {
	l := &llm{script: []func(http.ResponseWriter, http.Flusher){
		sse(chunk(`{"role":"assistant","tool_calls":[{"index":0,"id":"call_1","type":"function","function":{"name":"echo","arguments":"{}"}}]}`, ""),
			chunk(`{}`, "tool_calls")),
		sse(chunk(`{"role":"assistant","content":"failed"}`, ""), chunk(`{}`, "stop")),
	}}
	events := runSub(t, l, map[string]any{
		"runId": "r2", "prompt": "x", "tools": []any{echoTool()}, "maxSteps": 5,
	}, func(op string, raw json.RawMessage) any {
		if op == "validate" {
			return map[string]any{"success": true, "value": map[string]any{}}
		}
		return map[string]any{"error": "boom"}
	})
	for _, ev := range events {
		if ev.Type == "added" || ev.Type == "delta" || ev.Type == "tool" {
			t.Fatalf("progress event without progress: %+v", ev)
		}
	}
	last := events[len(events)-1]
	if last.Type != "end" || last.Text != "failed" || len(last.Error) > 0 {
		t.Fatalf("end %+v", last)
	}
	if !strings.Contains(l.bodies[1], "boom") || strings.Contains(l.bodies[1], `"tool_choice":"none"`) {
		t.Fatalf("second request %s", l.bodies[1])
	}
}

func TestSubagentModelError(t *testing.T) {
	r := &Runner{SubagentModel: func(*SubagentRequest) (provider.LanguageModel, error) { return nil, errNoModel }}
	rec := httptest.NewRecorder()
	r.ServeSubagent(rec, httptest.NewRequest("POST", SubagentRunPath, strings.NewReader(`{"runId":"r3"}`)))
	if !strings.Contains(rec.Body.String(), `"type":"fallback"`) {
		t.Fatalf("%s", rec.Body.String())
	}
}

var errNoModel = &ai.TypeError{Message: "no model"}

func TestFinalReportStep(t *testing.T) {
	if _, ok := finalReportStep(0, 1, nil); ok {
		t.Fatal("maxSteps 1")
	}
	if _, ok := finalReportStep(1, 3, nil); ok {
		t.Fatal("not last")
	}
	msgs, ok := finalReportStep(2, 3, []ai.ModelMessage{ai.UserMessage("a")})
	if !ok || len(msgs) != 2 {
		t.Fatal("last step")
	}
}

func TestBudgetNote(t *testing.T) {
	// emptySubagentResult.test.ts's budgetNote cases.
	if budgetNote(79, 100) != "" || budgetNote(99, 100) != "" || budgetNote(5, 9) != "" {
		t.Fatal("outside the last fifth / report step / small budget")
	}
	want := "Step budget: this is step 81 of 100. 19 more step(s) may call tools; after that you must write your final answer. " +
		"Lock in finished work first — for code, run the checks and save (or commit, if your task asks for commits) what is done — before starting anything new."
	if got := budgetNote(80, 100); got != want {
		t.Fatalf("budgetNote(80, 100) = %q", got)
	}
	if !strings.Contains(budgetNote(98, 100), "1 more step(s)") {
		t.Fatal("step 99 of 100")
	}
	if budgetNote(8, 11) == "" || budgetNote(7, 11) != "" {
		t.Fatal("ceil(11/5) = 3: steps 8 and 9 warn")
	}
}

func TestTaskSetupSteps(t *testing.T) {
	rec, tpl := jsjson.NewObject(), jsjson.NewObject()
	if taskSetupSteps(rec, tpl) != 100 {
		t.Fatal("default")
	}
	tpl.Set("maxSteps", float64(200))
	if taskSetupSteps(rec, tpl) != 200 {
		t.Fatal("settings")
	}
	rec.Set("maxSteps", float64(40))
	if taskSetupSteps(rec, tpl) != 40 {
		t.Fatal("the Task call's own")
	}
	rec.Set("maxSteps", float64(9000))
	if taskSetupSteps(rec, nil) != 500 {
		t.Fatal("clamped")
	}
}

func TestSubagentTrackerDeltas(t *testing.T) {
	tr := &subagentTracker{}
	tr.init([]ai.UIMessagePart{{Type: "text", Text: "he", State: "streaming"}})
	d := tr.deltas("t", "m", []ai.UIMessagePart{{Type: "text", Text: "hello", State: "done"}})
	if len(d) != 2 {
		t.Fatalf("%d deltas", len(d))
	}
	b, _ := json.Marshal(d)
	if !strings.Contains(string(b), `"type":"text_append","messageId":"m","threadId":"t","seq":1,"partIndex":0,"partType":"text","text":"llo"`) ||
		!strings.Contains(string(b), `"type":"text_done"`) {
		t.Fatalf("%s", b)
	}
	if d := tr.deltas("t", "m", []ai.UIMessagePart{{Type: "text", Text: "hello", State: "done"}}); len(d) != 0 {
		t.Fatalf("unchanged: %v", d)
	}
	d = tr.deltas("t", "m", []ai.UIMessagePart{{Type: "text", Text: "hello", State: "done"}, {Type: "tool-echo", ToolCallID: "c", State: "input-streaming"}})
	if len(d) != 1 {
		t.Fatalf("part add %v", d)
	}
	d = tr.deltas("t", "m", []ai.UIMessagePart{{Type: "text", Text: "hello", State: "done"}, {Type: "tool-echo", ToolCallID: "c", State: "output-available", Output: "ok"}})
	b, _ = json.Marshal(d)
	if len(d) != 1 || !strings.Contains(string(b), `"type":"tool_output_set"`) || !strings.Contains(string(b), `"output":"ok","state":"output-available"`) {
		t.Fatalf("%s", b)
	}
}

func TestSubagentCancel(t *testing.T) {
	block := make(chan struct{})
	l := &llm{script: []func(http.ResponseWriter, http.Flusher){
		func(w http.ResponseWriter, f http.Flusher) {
			io.WriteString(w, chunk(`{"role":"assistant","content":"partial"}`, ""))
			f.Flush()
			<-block
		},
	}}
	srv := httptest.NewServer(http.HandlerFunc(l.handler))
	t.Cleanup(srv.Close)
	t.Cleanup(func() { close(block) }) // runs before srv.Close
	r := &Runner{Fetch: srv.Client().Do}
	r.SubagentModel = func(*SubagentRequest) (provider.LanguageModel, error) {
		return openaicompat.New(openaicompat.Settings{Name: "test", BaseURL: srv.URL, APIKey: "k", Fetch: srv.Client().Do}).ChatModel("m"), nil
	}
	mux := http.NewServeMux()
	mux.HandleFunc(SubagentRunPath, r.ServeSubagent)
	mux.HandleFunc(SubagentReplyPath, r.ServeSubagentReply)
	gs := httptest.NewServer(mux)
	t.Cleanup(gs.Close)
	resp, err := http.Post(gs.URL+SubagentRunPath, "application/json", strings.NewReader(`{"runId":"rc","prompt":"x","maxSteps":3,"progress":true,"deltaThreadId":"t","deltaMessageId":"m"}`))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 1<<20), 16<<20)
	var end subEvent
	for sc.Scan() {
		var ev subEvent
		if strings.TrimSpace(sc.Text()) == "" || json.Unmarshal(sc.Bytes(), &ev) != nil {
			continue
		}
		if ev.Type == "added" {
			r2, err := http.Post(gs.URL+SubagentReplyPath, "application/json", strings.NewReader(`{"runId":"rc","cancel":true}`))
			if err != nil {
				t.Fatal(err)
			}
			r2.Body.Close()
		}
		if ev.Type == "end" {
			end = ev
		}
	}
	if !strings.Contains(string(end.Error), "AbortError") || !strings.Contains(string(end.FinalMessage), "partial") {
		t.Fatalf("end %+v %s", end, end.FinalMessage)
	}
}

// With nativeTools, Go runs the subagent's Read itself; Bash (tagged too)
// still goes to Node, and the visits Go owes Node arrive with the next call
// or the end.
func TestSubagentNativeTools(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("hello native\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	schema := map[string]any{"type": "object", "properties": map[string]any{"file_path": map[string]any{"type": "string"}, "command": map[string]any{"type": "string"}}}
	tools := []any{
		map[string]any{"name": "Read", "description": "read", "inputSchema": schema, "native": map[string]any{"kind": "Read", "safetyMode": "exact"}},
		map[string]any{"name": "Bash", "description": "bash", "inputSchema": schema, "native": map[string]any{"kind": "Bash", "safetyMode": "exact"}},
	}
	script := func() *llm {
		return &llm{script: []func(http.ResponseWriter, http.Flusher){
			sse(chunk(`{"role":"assistant","tool_calls":[{"index":0,"id":"call_r","type":"function","function":{"name":"Read","arguments":"{\"file_path\":\"a.txt\"}"}}]}`, ""),
				chunk(`{}`, "tool_calls"), usageChunk),
			sse(chunk(`{"role":"assistant","tool_calls":[{"index":0,"id":"call_b","type":"function","function":{"name":"Bash","arguments":"{\"command\":\"true\",\"description\":\"d\"}"}}]}`, ""),
				chunk(`{}`, "tool_calls"), usageChunk),
			sse(chunk(`{"role":"assistant","content":"ok"}`, ""), chunk(`{}`, "stop"), usageChunk),
		}}
	}
	run := func(native any) (*llm, []nodebridge.TurnToolRequest, []subEvent) {
		l := script()
		var mu sync.Mutex
		var calls []nodebridge.TurnToolRequest
		req := map[string]any{"runId": "rn", "threadId": "t1", "prompt": "x", "tools": tools, "maxSteps": 4}
		if native != nil {
			req["nativeTools"] = native
		}
		events := runSub(t, l, req, func(op string, raw json.RawMessage) any {
			switch op {
			case "validate":
				var v nodebridge.TurnValidateRequest
				_ = json.Unmarshal(raw, &v)
				return map[string]any{"success": true, "value": v.Input}
			case "tool":
				var r nodebridge.TurnToolRequest
				_ = json.Unmarshal(raw, &r)
				mu.Lock()
				calls = append(calls, r)
				mu.Unlock()
				return map[string]any{"output": "from node"}
			}
			return map[string]any{}
		})
		return l, calls, events
	}

	l, calls, events := run(map[string]any{"root": dir, "timeoutMs": 60000, "longTimeoutMs": 60000, "maxTimeoutMs": 60000})
	if len(calls) != 1 || calls[0].ToolName != "Bash" {
		t.Fatalf("node calls %+v", calls)
	}
	if len(calls[0].Rearview) != 1 || calls[0].Rearview[0] != (nodebridge.RearviewVisit{Tool: "Read", Mark: rearviewOK}) {
		t.Fatalf("rearview %+v", calls[0].Rearview)
	}
	if !strings.Contains(l.bodies[1], "hello native") {
		t.Fatalf("second request %s", l.bodies[1])
	}
	if end := events[len(events)-1]; end.Type != "end" || end.Text != "ok" {
		t.Fatalf("end %+v", end)
	}

	// Without nativeTools every tool is Node's.
	_, calls, _ = run(nil)
	if len(calls) != 2 || calls[0].ToolName != "Read" || calls[1].ToolName != "Bash" {
		t.Fatalf("node calls %+v", calls)
	}
}

func TestSubagentNativeBash(t *testing.T) {
	if !bashNativeSupported {
		t.Skip("no native bash here")
	}
	dir := t.TempDir()
	schema := map[string]any{"type": "object", "properties": map[string]any{"command": map[string]any{"type": "string"}}}
	tools := []any{map[string]any{"name": "Bash", "description": "bash", "inputSchema": schema, "native": map[string]any{"kind": "Bash", "safetyMode": "exact"}}}
	l := &llm{script: []func(http.ResponseWriter, http.Flusher){
		sse(chunk(`{"role":"assistant","tool_calls":[{"index":0,"id":"call_b","type":"function","function":{"name":"Bash","arguments":"{\"command\":\"echo \\\"$ALMA_THREAD_ID/$ALMA_MESSAGE_ID/$ALMA_TOOL_CALL_ID\\\"\",\"description\":\"d\"}"}}]}`, ""),
			chunk(`{}`, "tool_calls"), usageChunk),
		sse(chunk(`{"role":"assistant","tool_calls":[{"index":0,"id":"call_d","type":"function","function":{"name":"Bash","arguments":"{\"command\":\"sudo touch x # DENY\",\"description\":\"d\"}"}}]}`, ""),
			chunk(`{}`, "tool_calls"), usageChunk),
		sse(chunk(`{"role":"assistant","content":"ok"}`, ""), chunk(`{}`, "stop"), usageChunk),
	}}
	var mu sync.Mutex
	var bash []nodebridge.TurnBashRequest
	var tool int
	native := map[string]any{"root": dir, "timeoutMs": 60000, "longTimeoutMs": 60000, "maxTimeoutMs": 60000,
		"bash": map[string]any{"shell": "/bin/bash", "shellArgs": []string{"-c"}, "env": map[string]string{"PATH": os.Getenv("PATH"), "HOME": dir}, "scratchDir": dir}}
	req := map[string]any{"runId": "rb", "threadId": "t1", "prompt": "x", "tools": tools, "maxSteps": 4, "nativeTools": native,
		"bashContext": map[string]any{"threadId": "t1", "messageId": "m9"}}
	events := runSub(t, l, req, func(op string, raw json.RawMessage) any {
		mu.Lock()
		defer mu.Unlock()
		switch op {
		case "validate":
			var v nodebridge.TurnValidateRequest
			_ = json.Unmarshal(raw, &v)
			return map[string]any{"success": true, "value": v.Input}
		case "bash":
			var r nodebridge.TurnBashRequest
			_ = json.Unmarshal(raw, &r)
			bash = append(bash, r)
			if r.Op == "gate" {
				if strings.Contains(r.Command, "DENY") {
					return map[string]any{"error": "[Bash Permission] Command denied by user.", "approvalDecision": map[string]any{"approved": false}}
				}
				return map[string]any{"allowed": true}
			}
			return map[string]any{}
		case "tool":
			tool++
		}
		return map[string]any{"output": "from node"}
	})
	if tool != 0 {
		t.Fatalf("%d tool calls reached Node", tool)
	}
	var gates, streamed []string
	for _, b := range bash {
		switch b.Op {
		case "gate":
			gates = append(gates, b.Command)
		case "stream":
			streamed = append(streamed, b.Stdout)
		default:
			t.Fatalf("op %q went to the run's channel", b.Op)
		}
	}
	if len(gates) != 1 || !strings.Contains(gates[0], "DENY") {
		t.Fatalf("gates %q", gates)
	}
	if strings.Join(streamed, "") != "t1/m9/call_b\n" {
		t.Fatalf("streamed %q", streamed)
	}
	if !strings.Contains(l.bodies[1], `t1/m9/call_b\\n`) || !strings.Contains(l.bodies[2], "Command denied by user") {
		t.Fatalf("requests\n%s\n%s", l.bodies[1], l.bodies[2])
	}
	if end := events[len(events)-1]; end.Type != "end" || end.Text != "ok" {
		t.Fatalf("end %+v", end)
	}
}

func TestSubagentNativeSkill(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("---\nname: notes\ndescription: d\n---\nUse the notes CLI.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	schema := map[string]any{"type": "object", "properties": map[string]any{"skill": map[string]any{"type": "string"}}}
	tools := []any{map[string]any{"name": "Skill", "description": "skill", "inputSchema": schema, "native": map[string]any{"kind": "Skill", "safetyMode": "exact"}}}
	l := &llm{script: []func(http.ResponseWriter, http.Flusher){
		sse(chunk(`{"role":"assistant","tool_calls":[{"index":0,"id":"call_s","type":"function","function":{"name":"Skill","arguments":"{\"skill\":\" Notes \"}"}}]}`, ""),
			chunk(`{}`, "tool_calls"), usageChunk),
		sse(chunk(`{"role":"assistant","content":"ok"}`, ""), chunk(`{}`, "stop"), usageChunk),
	}}
	var calls int
	req := map[string]any{"runId": "rs", "threadId": "t1", "prompt": "x", "tools": tools, "maxSteps": 4,
		"nativeTools": map[string]any{"timeoutMs": 60000, "longTimeoutMs": 60000, "maxTimeoutMs": 60000, "skills": map[string]any{
			"list":      []any{map[string]any{"id": "s1", "name": "notes", "path": dir, "enabled": true}},
			"available": []any{"notes"},
		}}}
	runSub(t, l, req, func(op string, raw json.RawMessage) any {
		switch op {
		case "validate":
			var v nodebridge.TurnValidateRequest
			_ = json.Unmarshal(raw, &v)
			return map[string]any{"success": true, "value": v.Input}
		case "tool":
			calls++
			return map[string]any{"output": "from node"}
		}
		return map[string]any{}
	})
	if calls != 0 {
		t.Fatalf("%d tool calls reached node", calls)
	}
	if !strings.Contains(l.bodies[1], "# Skill: notes") || !strings.Contains(l.bodies[1], "Use the notes CLI.") {
		t.Fatalf("second request %s", l.bodies[1])
	}
}
