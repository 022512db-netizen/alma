package turns

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/yetone/alma/server-go/ai"
	"github.com/yetone/alma/server-go/ai/acp"
	"github.com/yetone/alma/server-go/ai/jsjson"
)

type traceStepRow struct {
	seq         int
	stepNumber  int
	stepType    string
	finish      string
	rawFinish   string
	inTok       int
	outTok      int
	toolCount   int
	toolNames   string
	textPreview string
	durationMs  int64
}

func readTraceSteps(t *testing.T, op *opTrace) []traceStepRow {
	t.Helper()
	rows, err := op.db.Query(`SELECT seq, step_number, step_type, COALESCE(finish_reason,''), COALESCE(raw_finish_reason,''),
		input_tokens, output_tokens, tool_call_count, COALESCE(tool_names,''), COALESCE(text_preview,''), duration_ms
		FROM agent_op_trace_steps WHERE op_id = ? ORDER BY seq ASC`, op.id)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []traceStepRow
	for rows.Next() {
		var r traceStepRow
		if err := rows.Scan(&r.seq, &r.stepNumber, &r.stepType, &r.finish, &r.rawFinish,
			&r.inTok, &r.outTok, &r.toolCount, &r.toolNames, &r.textPreview, &r.durationMs); err != nil {
			t.Fatal(err)
		}
		out = append(out, r)
	}
	return out
}

func acpDynInput(id, name string) *jsjson.Object {
	return jsjson.Obj("toolCallId", id, "toolName", name, "args", jsjson.NewObject())
}

func TestACPStepTrackerMultiRoundAndToolNames(t *testing.T) {
	db := traceTestDB(t)
	tick := traceClock(t)
	ctx := context.Background()
	op := startTrace(ctx, db, "t-acp--m1", "t-acp", "acp-claude", "claude-opus-4-6")

	emit := func(o *jsjson.Object) {
		raw, err := jsjson.Marshal(o)
		if err != nil {
			t.Fatal(err)
		}
		op.recordStep(ctx, raw)
	}

	parents := map[string]string{"child_1": "task_1"}
	tr := newACPStepTracker(func(id string) string { return parents[id] }, emit)

	// Round 0: text + Read + Grep (with duplicate tool-call update and rename from ID -> Grep)
	tick(100)
	tr.Observe(ai.StreamPart{Type: "text-delta", Text: "Checking files."})
	tr.Observe(ai.StreamPart{Type: "tool-input-start", ID: "c1", ToolName: "Read"})
	tr.Observe(ai.StreamPart{Type: "tool-call", ToolCallID: "c1", ToolName: acp.AgentDynamicToolName, Input: acpDynInput("c1", "Read")})
	// Duplicate update for c1 must not duplicate tool name
	tr.Observe(ai.StreamPart{Type: "tool-call", ToolCallID: "c1", ToolName: acp.AgentDynamicToolName, Input: acpDynInput("c1", "Read")})
	tr.Observe(ai.StreamPart{Type: "tool-input-start", ID: "c2", ToolName: "c2"})
	tr.Observe(ai.StreamPart{Type: "tool-call", ToolCallID: "c2", ToolName: acp.AgentDynamicToolName, Input: acpDynInput("c2", "Grep")})
	tick(400)
	tr.Observe(ai.StreamPart{Type: "tool-result", ToolCallID: "c1"})
	tick(200)
	tr.Observe(ai.StreamPart{Type: "tool-result", ToolCallID: "c2"})
	// Round 0 ended at t=700ms

	// Round 1: 300ms model think time before emitting Task + subagent child tool
	tick(300)
	tr.Observe(ai.StreamPart{Type: "tool-input-start", ID: "task_1", ToolName: "Task"})
	tr.Observe(ai.StreamPart{Type: "tool-call", ToolCallID: "task_1", ToolName: acp.AgentDynamicToolName, Input: acpDynInput("task_1", "Task")})
	// Subagent child call inside Task must not split or pollute parent trace step
	tr.Observe(ai.StreamPart{Type: "tool-input-start", ID: "child_1", ToolName: "Bash"})
	tr.Observe(ai.StreamPart{Type: "tool-call", ToolCallID: "child_1", ToolName: acp.AgentDynamicToolName, Input: acpDynInput("child_1", "Bash")})
	tr.Observe(ai.StreamPart{Type: "tool-result", ToolCallID: "child_1"})
	tick(500)
	tr.Observe(ai.StreamPart{Type: "tool-result", ToolCallID: "task_1"})
	// Round 1 ended at t=1500ms

	// Round 2: final reply (200ms think + 100ms stream)
	tick(200)
	tr.Observe(ai.StreamPart{Type: "text-delta", Text: "All fixed."})
	tick(100)

	inTok, outTok, totTok := 12000, 450, 12450
	finalStep := tr.FinishStep(&ai.StepResult{
		StepNumber:      0,
		FinishReason:    "stop",
		RawFinishReason: "end_turn",
		Usage: ai.Usage{
			InputTokens:  &inTok,
			OutputTokens: &outTok,
			TotalTokens:  &totTok,
		},
	})
	emit(finalStep)

	steps := readTraceSteps(t, op)
	if len(steps) != 3 {
		t.Fatalf("got %d steps, want 3: %+v", len(steps), steps)
	}
	if steps[0].stepType != "call_tool" || steps[0].toolNames != `["Read","Grep"]` || steps[0].toolCount != 2 || steps[0].textPreview != "Checking files." || steps[0].durationMs != 700 || steps[0].inTok != 0 {
		t.Fatalf("step 0 = %+v", steps[0])
	}
	if steps[1].stepType != "call_tool" || steps[1].toolNames != `["Task"]` || steps[1].toolCount != 1 || steps[1].textPreview != "" || steps[1].durationMs != 800 || steps[1].inTok != 0 {
		t.Fatalf("step 1 = %+v", steps[1])
	}
	if steps[2].stepType != "call_llm" || steps[2].toolNames != "" || steps[2].toolCount != 0 || steps[2].textPreview != "All fixed." || steps[2].durationMs != 300 || steps[2].inTok != 12000 || steps[2].outTok != 450 || steps[2].rawFinish != "end_turn" {
		t.Fatalf("step 2 = %+v", steps[2])
	}

	row := opRow(t, db, op.id)
	expect(t, "acp op summary", row, map[string]any{
		"step_count":                 int64(3),
		"input_tokens":               int64(12000),
		"output_tokens":              int64(450),
		"total_tokens":               int64(12450),
		"context_tokens":             int64(12000),
		"duration_ms":                int64(1800),
		"turn_end_reason":            "end-turn",
		"turn_end_reason_normalized": "stop",
	})
}

func TestACPStepTrackerEndingOnToolCallHasNoPhantomReplyStep(t *testing.T) {
	db := traceTestDB(t)
	tick := traceClock(t)
	ctx := context.Background()
	op := startTrace(ctx, db, "t-acp--m2", "t-acp", "acp-claude", "claude-opus-4-6")

	emit := func(o *jsjson.Object) {
		raw, err := jsjson.Marshal(o)
		if err != nil {
			t.Fatal(err)
		}
		op.recordStep(ctx, raw)
	}
	tr := newACPStepTracker(nil, emit)

	tick(250)
	tr.Observe(ai.StreamPart{Type: "tool-input-start", ID: "c1", ToolName: "Edit"})
	tr.Observe(ai.StreamPart{Type: "tool-call", ToolCallID: "c1", ToolName: acp.AgentDynamicToolName, Input: acpDynInput("c1", "Edit")})
	tr.Observe(ai.StreamPart{Type: "tool-result", ToolCallID: "c1"})
	// Empty reasoning delta must not trigger phantom split
	tr.Observe(ai.StreamPart{Type: "reasoning-delta", Text: ""})
	tick(50)

	inTok, outTok := 5000, 100
	emit(tr.FinishStep(&ai.StepResult{
		FinishReason:    "stop",
		RawFinishReason: "end_turn",
		Usage:           ai.Usage{InputTokens: &inTok, OutputTokens: &outTok},
	}))

	steps := readTraceSteps(t, op)
	if len(steps) != 1 {
		t.Fatalf("got %d steps, want 1: %+v", len(steps), steps)
	}
	if steps[0].stepType != "call_tool" || steps[0].toolNames != `["Edit"]` || steps[0].inTok != 5000 {
		t.Fatalf("step 0 = %+v", steps[0])
	}
}

func TestACPStepTrackerReusedToolIDAndAbortFlush(t *testing.T) {
	db := traceTestDB(t)
	tick := traceClock(t)
	ctx := context.Background()
	op := startTrace(ctx, db, "t-acp--m3", "t-acp", "acp-codex", "codex")

	emit := func(o *jsjson.Object) {
		raw, err := jsjson.Marshal(o)
		if err != nil {
			t.Fatal(err)
		}
		op.recordStep(ctx, raw)
	}
	tr := newACPStepTracker(nil, emit)

	// Two sequential rounds reusing the exact same toolCallId "call_1"
	tick(100)
	tr.Observe(ai.StreamPart{Type: "tool-call", ToolCallID: "call_1", ToolName: acp.AgentDynamicToolName, Input: acpDynInput("call_1", "Bash")})
	tr.Observe(ai.StreamPart{Type: "tool-result", ToolCallID: "call_1"})
	tick(200)
	tr.Observe(ai.StreamPart{Type: "tool-call", ToolCallID: "call_1", ToolName: acp.AgentDynamicToolName, Input: acpDynInput("call_1", "Edit")})
	tr.Observe(ai.StreamPart{Type: "tool-result", ToolCallID: "call_1"})
	tick(50)
	// Aborted before round 3 starts: FlushPending preserves round 2 too
	tr.FlushPending()
	tr.FlushPending() // idempotent

	steps := readTraceSteps(t, op)
	if len(steps) != 2 {
		t.Fatalf("got %d steps, want 2: %+v", len(steps), steps)
	}
	if steps[0].toolNames != `["Bash"]` || steps[1].toolNames != `["Edit"]` {
		t.Fatalf("unexpected tool names: %+v", steps)
	}
}

func TestTraceRecordStepUnwrapsRawACPDynamicToolName(t *testing.T) {
	db := traceTestDB(t)
	ctx := context.Background()
	op := startTrace(ctx, db, "t-acp--m4", "t-acp", "acp", "claude")
	op.recordStep(ctx, json.RawMessage(`{"stepNumber":0,"finishReason":"tool-calls","usage":{},"toolCalls":[{"toolCallId":"c1","toolName":"acp.acp_provider_agent_dynamic_tool","input":{"toolCallId":"c1","toolName":"Bash","args":{"cmd":"ls"}}},{"toolCallId":"c2","toolName":"acp.acp_provider_agent_dynamic_tool"}]}`))
	steps := readTraceSteps(t, op)
	if len(steps) != 1 || steps[0].toolNames != `["Bash"]` {
		t.Fatalf("expected unwrapped Bash and no raw wrapper name, got %+v", steps)
	}
}
