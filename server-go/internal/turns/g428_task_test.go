package turns

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/nodebridge"
)

// G428: a Task call's own max_steps and reasoning_effort land on the record
// as task.ts puts them, and each hand-off to Node says why.
func TestG428TaskStepsEffort(t *testing.T) {
	skipTaskOnWindows(t)
	tr, _, m := taskTurn(t)
	b := &fakeTaskBridge{
		begin: nodebridge.TurnTaskResponse{ThreadID: sp("th1"), ParentMessageID: sp("m1"), WorkspacePath: "/w",
			Resolved: &nodebridge.TurnTaskResolved{SubagentType: "general-purpose", Agent: &nodebridge.TurnTaskAgent{ID: "developer", Name: "Developer", ExecutionMode: "general-purpose", ReasoningEffort: sp("high")}}},
		run: nodebridge.TurnTaskResponse{Success: true, Result: json.RawMessage(`"ok"`), Status: json.RawMessage(`"completed"`), CreatedAt: json.RawMessage(`"c"`), UpdatedAt: json.RawMessage(`"u"`)},
	}
	if _, err := tr.nativeTask(context.Background(), b, m, taskIn(t, `{"description":"Big","prompt":"p","max_steps":"250","reasoning_effort":"low"}`), "call1"); err != nil {
		t.Fatal(err)
	}
	keys, vals := fieldsMap(b.reqs[1].Fields)
	if got := strings.Join(keys, ","); got != "id,description,prompt,subagentType,agentProfileId,agentProfileName,agentExecutionMode,missionId,runId,handoffId,model,reasoningEffort,reasoningEffortFromCaller,resumeFrom,runInBackground,parentThreadId,parentMessageId,parentToolCallId,workspacePath,status,createdAt,updatedAt,maxSteps" {
		t.Errorf("keys = %s", got)
	}
	if vals["reasoningEffort"] != `"low"` || vals["reasoningEffortFromCaller"] != "true" || vals["maxSteps"] != "250" {
		t.Errorf("vals = %v", vals)
	}

	b.reqs = nil
	if _, err := tr.nativeTask(context.Background(), b, m, taskIn(t, `{"description":"Look","prompt":"again","resume":"old","max_steps":3,"reasoning_effort":"max"}`), "call2"); err != nil {
		t.Fatal(err)
	}
	keys, vals = fieldsMap(b.reqs[1].Fields)
	if got := strings.Join(keys, ","); got != "prompt,status,result,runInBackground,maxSteps,reasoningEffort,reasoningEffortFromCaller,agentProfileId,agentProfileName,agentExecutionMode,missionId,runId,handoffId,parentThreadId,parentMessageId,parentToolCallId,updatedAt" {
		t.Errorf("resume keys = %s", got)
	}
	if vals["maxSteps"] != "10" || vals["reasoningEffort"] != `"max"` || vals["reasoningEffortFromCaller"] != "true" {
		t.Errorf("resume vals = %v", vals)
	}

	for in, why := range map[string]string{
		`{"description":"d","prompt":"p","handoff":{"harness":{"enabled":true}}}`: "mission harness",
		`{"description":"d","prompt":"p","resume":"unknown"}`:                     "resume of a task Go does not hold",
		`{"description":"d","prompt":"p","max_steps":-4}`:                         "max_steps",
		`{"description":"d","prompt":"p","reasoning_effort":"turbo"}`:             "reasoning_effort",
		`{"description":"d","prompt":7}`:                                          "prompt not a string",
		`{"description":"d","prompt":"p","run_in_background":"yes"}`:              "run_in_background not a boolean",
	} {
		_, err := tr.nativeTask(context.Background(), b, m, taskIn(t, in), "c")
		if got := nodeWhyOf(err); got != why {
			t.Errorf("%s: why %q, want %q", in, got, why)
		}
	}
	if got := nodeWhyOf(func() error { _, err := tr.nativeTask(context.Background(), nil, m, taskIn(t, `{}`), "c"); return err }()); got != "no task bridge" {
		t.Errorf("nil bridge: %q", got)
	}
}
