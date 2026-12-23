package acpsession

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/ai/jsjson"
)

func jobj(t *testing.T, s string) *jsjson.Object {
	t.Helper()
	v, err := jsjson.Decode([]byte(s))
	if err != nil {
		t.Fatal(err)
	}
	return v.(*jsjson.Object)
}

type updRig struct {
	m         *Manager
	s         *Session
	h         UpdateHooks
	comp      []string
	results   []ToolExecutionResult
	windows   map[string]int
	approvals []ApprovalRequest
	approval  Approval
	questions []QuestionRequest
	answer    QuestionResult
}

func newUpdRig(t *testing.T) *updRig {
	r := &updRig{m: newRig(t).m, windows: map[string]int{}}
	r.s = &Session{Key: "th:prov", ThreadID: "th", ProviderID: "prov", Config: SessionConfig{RequestThreadID: "req-th"}, currentModelID: "opus"}
	r.h = UpdateHooks{
		OnCompaction:         func(th string, c CompactionStatus) { r.comp = append(r.comp, th+"/"+string(c.Kind)) },
		OnToolResult:         func(x ToolExecutionResult) { r.results = append(r.results, x) },
		RecordReportedWindow: func(k string, w int) { r.windows[k] = w },
		RequestApproval: func(_ context.Context, a ApprovalRequest) (Approval, error) {
			r.approvals = append(r.approvals, a)
			return r.approval, nil
		},
		RequestUserQuestion: func(_ context.Context, q QuestionRequest) (QuestionResult, error) {
			r.questions = append(r.questions, q)
			return r.answer, nil
		},
		HookContext: func() (string, bool) { return "chat", false },
	}
	return r
}

func TestObserveCompaction(t *testing.T) {
	r := newUpdRig(t)
	if out := r.m.observeUpdate(r.s, r.h, jobj(t, `{"sessionId":"s1","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"Compacting..."}}}`)); out != nil {
		t.Fatalf("status-only update passed through: %s", jsjson.MarshalString(out))
	}
	out := r.m.observeUpdate(r.s, r.h, jobj(t, `{"sessionId":"s1","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"Compacting failed: too_few_groupsPrompt is too long"}}}`))
	if got := jsjson.MarshalString(out); !strings.Contains(got, `"text":"\n\nCompacting failed: Prompt is too long (too_few_groups)"`) {
		t.Fatalf("failed compaction text: %s", got)
	}
	if strings.Join(r.comp, ",") != "req-th/started,req-th/failed" {
		t.Fatalf("callbacks %v", r.comp)
	}
	plain := jobj(t, `{"sessionId":"s1","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"hi"}}}`)
	if r.m.observeUpdate(r.s, r.h, plain) != plain {
		t.Fatal("an ordinary chunk should pass through unchanged")
	}
}

func TestObserveParentageAndResults(t *testing.T) {
	r := newUpdRig(t)
	r.m.observeUpdate(r.s, r.h, jobj(t, `{"sessionId":"sub-1","update":{"sessionUpdate":"tool_call","toolCallId":"child","_meta":{"claudeCode":{"parentToolUseId":"task-1"}}}}`))
	r.m.observeUpdate(r.s, r.h, jobj(t, `{"sessionId":"s1","update":{"sessionUpdate":"tool_call_update","toolCallId":"task-2","_meta":{"claudeCode":{"toolResponse":{"isAsync":true}}}}}`))
	if r.m.ToolParent("child") != "task-1" || r.m.TaskSession("task-1") != "sub-1" || r.m.ToolParent("task-2") != "" {
		t.Fatal("parentage not tracked")
	}
	if !r.m.IsAsyncLaunch("task-2") || r.m.IsAsyncLaunch("child") {
		t.Fatal("async launches not tracked")
	}
	r.m.observeUpdate(r.s, r.h, jobj(t, `{"sessionId":"sub-1","update":{"sessionUpdate":"tool_call_update","toolCallId":"child","title":"Read","status":"failed","rawOutput":{"error":"nope"}}}`))
	if len(r.results) != 2 {
		t.Fatalf("results %+v", r.results)
	}
	// ACP tool_call_update without status is an incremental in_progress update,
	// never a premature completion (Discord: tangcuyu).
	if x := r.results[0]; x.ToolName != "task-2" || x.Status != "in_progress" || x.IsError || x.Output != nil || !x.AsyncAgentLaunched {
		t.Fatalf("defaulted result %+v", x)
	}
	x := r.results[1]
	if x.ToolName != "Read" || !x.IsError || x.ParentToolCallID != "task-1" || x.ThreadID != "req-th" || x.ProviderID != "prov" || x.AsyncAgentLaunched {
		t.Fatalf("result %+v", x)
	}
	if b, _ := json.Marshal(x.Output); string(b) != `{"error":"nope"}` {
		t.Fatalf("output %s", b)
	}

	// toolResponse.status == "async_launched" also marks async launch.
	r.m.observeUpdate(r.s, r.h, jobj(t, `{"sessionId":"s1","update":{"sessionUpdate":"tool_call_update","toolCallId":"task-3","status":"completed","_meta":{"claudeCode":{"toolResponse":{"status":"async_launched"}}}}}`))
	if !r.m.IsAsyncLaunch("task-3") {
		t.Fatal("status=async_launched not tracked")
	}
	if got := r.results[2]; got.Status != "completed" || !got.AsyncAgentLaunched {
		t.Fatalf("async_launched result %+v", got)
	}
}

func TestObserveCommandsAndWindow(t *testing.T) {
	r := newUpdRig(t)
	var got []AvailableCommand
	r.m.mu.Lock()
	if r.m.listeners == nil {
		r.m.listeners = map[string]map[int]func([]AvailableCommand){}
	}
	r.m.listeners[r.s.Key] = map[int]func([]AvailableCommand){1: func(c []AvailableCommand) { got = c }}
	r.m.mu.Unlock()
	r.m.observeUpdate(r.s, r.h, jobj(t, `{"sessionId":"s1","update":{"sessionUpdate":"available_commands_update","availableCommands":[{"name":"compact","description":"Compact"}]}}`))
	if len(got) != 1 || got[0].Name != "compact" || len(r.s.AvailableCommands()) != 1 {
		t.Fatalf("commands %+v", got)
	}
	r.m.observeUpdate(r.s, r.h, jobj(t, `{"sessionId":"s1","update":{"sessionUpdate":"usage_update","size":1000000,"used":5,"cost":{"amount":1}}}`))
	if r.windows["prov:opus"] != 1000000 {
		t.Fatalf("windows %v", r.windows)
	}
}

const permParams = `{"sessionId":"s1","toolCall":{"toolCallId":"tc-1","title":"Bash","kind":"execute","rawInput":{"command":"ls"}},
"options":[{"optionId":"o-once","kind":"allow_once"},{"optionId":"o-always","kind":"allow_always"},{"optionId":"o-rej","kind":"reject_once"}]}`

func outcome(t *testing.T, v any) string {
	t.Helper()
	return jsjson.MarshalString(v)
}

func TestPermissionApproval(t *testing.T) {
	r := newUpdRig(t)
	r.approval = Approval{Approved: true, Action: "allow_always"}
	out, err := r.m.permission(context.Background(), r.s, r.h, toPlain(jobj(t, permParams)))
	if err != nil || outcome(t, out) != `{"outcome":{"outcome":"selected","optionId":"o-once"}}` {
		t.Fatalf("approve: %s %v", outcome(t, out), err)
	}
	a := r.approvals[0]
	wantMsg := "ACP requested permission for tool: Bash\nKind: execute\nInput:\n{\n  \"command\": \"ls\"\n}"
	if a.Message != wantMsg || a.Title != "Allow ACP Tool Permission?" || a.ThreadID != "req-th" || a.Source != "acp" {
		t.Fatalf("request %+v", a)
	}
	if md := jsjson.MarshalString(a.Metadata); md != `{"providerId":"prov","toolCallId":"tc-1","toolName":"Bash","kind":"execute","isSubagent":false,"source":"chat"}` {
		t.Fatalf("metadata %s", md)
	}
	if len(r.results) != 2 || r.results[0].Status != "permission-requested" || r.results[1].Status != "approval-responded" || r.results[1].ApprovalDecision.Action != "allow_always" {
		t.Fatalf("results %+v", r.results)
	}

	r = newUpdRig(t)
	r.approval = Approval{Approved: false, Action: "deny_with_reason", DenyReason: "not now"}
	out, _ = r.m.permission(context.Background(), r.s, r.h, toPlain(jobj(t, permParams)))
	if outcome(t, out) != `{"outcome":{"outcome":"selected","optionId":"o-rej"}}` {
		t.Fatalf("deny: %s", outcome(t, out))
	}
	if x := r.results[1]; x.Status != "permission-denied" || x.Output != "not now" || !x.IsError || x.ApprovalDecision.Reason != "not now" {
		t.Fatalf("deny result %+v", x)
	}

	r = newUpdRig(t)
	r.approval = Approval{Approved: true, Action: "allow_once"}
	out, _ = r.m.permission(context.Background(), r.s, r.h, toPlain(jobj(t, `{"toolCall":{"toolCallId":"tc-2"},"options":[{"optionId":"r","kind":"reject_once"}]}`)))
	if outcome(t, out) != `{"outcome":{"outcome":"cancelled"}}` || r.results[1].Output != "missing-allow-option" || r.approvals[0].Message != "ACP requested permission for tool: Unknown Tool" {
		t.Fatalf("missing allow: %s %+v %q", outcome(t, out), r.results, r.approvals[0].Message)
	}
}

// "Allow in This Chat" never picks the agent's own allow_always: Claude Code
// and Codex save it for every chat (Discord: humorce).
func TestAllowInThisChatStaysInThisChat(t *testing.T) {
	for name, c := range map[string]struct{ options, want string }{
		"claude bash":             {`[{"optionId":"allow-once","kind":"allow_once"},{"optionId":"allow-with-updates","kind":"allow_always"},{"optionId":"reject","kind":"reject_once"}]`, "allow-once"},
		"claude leaves plan mode": {`[{"optionId":"exit-plan-bypass","kind":"allow_always"},{"optionId":"exit-plan-default","kind":"allow_once"},{"optionId":"reject","kind":"reject_once"}]`, "exit-plan-default"},
		"codex command":           {`[{"optionId":"allow_once","kind":"allow_once"},{"optionId":"accept_execpolicy_amendment","kind":"allow_always"},{"optionId":"cancel","kind":"reject_once"}]`, "allow_once"},
		"no once, a session":      {`[{"optionId":"accept_execpolicy_amendment","kind":"allow_always"},{"optionId":"allow_for_session","kind":"allow_always"},{"optionId":"cancel","kind":"reject_once"}]`, "allow_for_session"},
		"only always":             {`[{"optionId":"always","kind":"allow_always"},{"optionId":"no","kind":"reject_once"}]`, "always"},
	} {
		for _, action := range []string{"allow_once", "allow_always"} {
			r := newUpdRig(t)
			r.approval = Approval{Approved: true, Action: action}
			out, err := r.m.permission(context.Background(), r.s, r.h, toPlain(jobj(t, `{"toolCall":{"toolCallId":"tc","title":"Bash","kind":"execute"},"options":`+c.options+`}`)))
			if want := `{"outcome":{"outcome":"selected","optionId":"` + c.want + `"}}`; err != nil || outcome(t, out) != want {
				t.Errorf("%s, %s: got %s %v, want %s", name, action, outcome(t, out), err, want)
			}
		}
	}
}

func TestElicitationBridge(t *testing.T) {
	r := newUpdRig(t)
	out, _ := r.m.elicitation(context.Background(), r.s, r.h, jobj(t, `{"mode":"url"}`))
	if outcome(t, out) != `{"action":"decline"}` || len(r.questions) != 0 {
		t.Fatalf("non-form: %s", outcome(t, out))
	}
	req := jobj(t, `{"mode":"form","message":"Pick one","toolCallId":"tc-9","requestedSchema":{"properties":{"q":{"title":"H","description":"D","enum":["a","b"]}}}}`)
	r.answer = QuestionResult{Action: "cancel"}
	if out, _ = r.m.elicitation(context.Background(), r.s, r.h, req); outcome(t, out) != `{"action":"cancel"}` {
		t.Fatalf("cancel: %s", outcome(t, out))
	}
	if md := jsjson.MarshalString(r.questions[0].Metadata); md != `{"providerId":"prov","toolCallId":"tc-9","source":"chat","isSubagent":false}` {
		t.Fatalf("metadata %s", md)
	}
	r.answer = QuestionResult{Action: "accept", Answers: []QuestionAnswer{{Selected: []string{"b"}}}}
	out, _ = r.m.elicitation(context.Background(), r.s, r.h, req)
	if got := outcome(t, out); !strings.HasPrefix(got, `{"action":"accept","content":{`) || !strings.Contains(got, `"b"`) {
		t.Fatalf("accept: %s", got)
	}
}
