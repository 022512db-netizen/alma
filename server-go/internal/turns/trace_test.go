package turns

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/internal/nodebridge"
	"github.com/yetone/alma/server-go/internal/store"
)

const traceTestSchema = `
CREATE TABLE agent_op_traces (id TEXT PRIMARY KEY, message_id TEXT NOT NULL, thread_id TEXT NOT NULL, surface TEXT NOT NULL DEFAULT 'chat',
 model TEXT, provider_id TEXT, status TEXT NOT NULL DEFAULT 'running', turn_end_reason TEXT NOT NULL DEFAULT 'unrecorded',
 turn_end_reason_normalized TEXT, turn_end_reason_source TEXT NOT NULL DEFAULT 'pending', step_count INTEGER NOT NULL DEFAULT 0,
 input_tokens INTEGER NOT NULL DEFAULT 0, output_tokens INTEGER NOT NULL DEFAULT 0, cached_input_tokens INTEGER NOT NULL DEFAULT 0,
 cache_write_input_tokens INTEGER NOT NULL DEFAULT 0, reasoning_tokens INTEGER NOT NULL DEFAULT 0, total_tokens INTEGER NOT NULL DEFAULT 0,
 context_tokens INTEGER NOT NULL DEFAULT 0, duration_ms INTEGER NOT NULL DEFAULT 0, error_name TEXT, error_message TEXT,
 provider_response_id TEXT, metadata TEXT, started_at TEXT NOT NULL, ended_at TEXT, created_at TEXT NOT NULL, updated_at TEXT NOT NULL);
CREATE TABLE agent_op_trace_steps (id TEXT PRIMARY KEY, op_id TEXT NOT NULL, message_id TEXT NOT NULL, thread_id TEXT NOT NULL,
 seq INTEGER NOT NULL, step_number INTEGER NOT NULL, step_type TEXT NOT NULL, raw_finish_reason TEXT, finish_reason TEXT,
 input_tokens INTEGER NOT NULL DEFAULT 0, output_tokens INTEGER NOT NULL DEFAULT 0, cached_input_tokens INTEGER NOT NULL DEFAULT 0,
 cache_write_input_tokens INTEGER NOT NULL DEFAULT 0, reasoning_tokens INTEGER NOT NULL DEFAULT 0, total_tokens INTEGER NOT NULL DEFAULT 0,
 tool_call_count INTEGER NOT NULL DEFAULT 0, tool_names TEXT, text_preview TEXT, warnings TEXT, provider_response_id TEXT,
 duration_ms INTEGER NOT NULL DEFAULT 0, metadata TEXT, created_at TEXT NOT NULL);
`

func traceTestDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if _, err := db.Exec(traceTestSchema); err != nil {
		t.Fatal(err)
	}
	return db
}

// traceClock steps traceNow by 10ms per call to tick.
func traceClock(t *testing.T) func(ms int64) {
	base := time.Date(2026, 11, 19, 1, 2, 3, 0, time.UTC)
	cur := base
	old := traceNow
	traceNow = func() time.Time { return cur }
	t.Cleanup(func() { traceNow = old })
	return func(ms int64) { cur = cur.Add(time.Duration(ms) * time.Millisecond) }
}

func opRow(t *testing.T, db *sql.DB, id string) map[string]any {
	t.Helper()
	rows, err := db.Query(`SELECT model, provider_id, status, turn_end_reason, turn_end_reason_normalized, turn_end_reason_source,
		step_count, input_tokens, output_tokens, cached_input_tokens, cache_write_input_tokens, reasoning_tokens, total_tokens,
		context_tokens, duration_ms, provider_response_id, error_name, error_message, started_at, ended_at FROM agent_op_traces WHERE id = ?`, id)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	cols, _ := rows.Columns()
	if !rows.Next() {
		t.Fatalf("no op row %s", id)
	}
	vals := make([]any, len(cols))
	ptrs := make([]any, len(cols))
	for i := range vals {
		ptrs[i] = &vals[i]
	}
	if err := rows.Scan(ptrs...); err != nil {
		t.Fatal(err)
	}
	m := map[string]any{}
	for i, c := range cols {
		if b, ok := vals[i].([]byte); ok {
			vals[i] = string(b)
		}
		m[c] = vals[i]
	}
	return m
}

func expect(t *testing.T, what string, got map[string]any, want map[string]any) {
	t.Helper()
	for k, v := range want {
		if g := got[k]; g != v {
			t.Errorf("%s: %s = %#v, want %#v", what, k, g, v)
		}
	}
}

func TestTraceLifecycle(t *testing.T) {
	db := traceTestDB(t)
	tick := traceClock(t)
	ctx := context.Background()
	op := startTrace(ctx, db, "t1--m", "t1", "plugin-openai.chat", "gpt-x")
	expect(t, "started", opRow(t, db, "op_t1--m"), map[string]any{
		"model": "plugin-openai.chat:gpt-x", "provider_id": "openai", "status": "running", "turn_end_reason": "unrecorded",
		"turn_end_reason_source": "pending", "started_at": "2026-11-19T01:02:03.000Z", "ended_at": nil,
	})
	tick(40)
	op.recordStep(ctx, json.RawMessage(`{"stepNumber":0,"finishReason":"tool-calls","usage":{"inputTokens":100,"outputTokens":20,
		"inputTokenDetails":{"cacheReadTokens":30,"cacheWriteTokens":5},"outputTokenDetails":{"reasoningTokens":4}},
		"toolCalls":[{"toolCallId":"c1","toolName":"Bash"},{"toolCallId":"c2","toolName":"Read"}],"text":"",
		"rawFinishReason":"TOOL_USE","response":{"id":"resp_1"},"warnings":[{"type":"other","message":""},{"z":1,"a":"é"},"plain",""]}`))
	tick(25)
	op.recordStep(ctx, json.RawMessage(`{"stepNumber":1,"finishReason":"stop","usage":{"inputTokens":0,"outputTokens":7,"totalTokens":9},
		"toolCalls":[],"text":"héllo 😀 there"}`))
	row := opRow(t, db, "op_t1--m")
	expect(t, "stepped", row, map[string]any{
		"step_count": int64(2), "input_tokens": int64(100), "output_tokens": int64(27), "cached_input_tokens": int64(30),
		"cache_write_input_tokens": int64(5), "reasoning_tokens": int64(4), "total_tokens": int64(129), "context_tokens": int64(100),
		"provider_response_id": "resp_1", "duration_ms": int64(65), "turn_end_reason": "stop", "turn_end_reason_normalized": "stop",
		"turn_end_reason_source": "step",
	})
	var names, warnings sql.NullString
	var stepType string
	var dur int64
	if err := db.QueryRow(`SELECT step_type, tool_names, warnings, duration_ms FROM agent_op_trace_steps WHERE id = 'op_t1--m__1'`).
		Scan(&stepType, &names, &warnings, &dur); err != nil {
		t.Fatal(err)
	}
	if stepType != "call_tool" || names.String != `["Bash","Read"]` || dur != 40 {
		t.Errorf("step 1 = %s %s %d", stepType, names.String, dur)
	}
	// {type,message:""}: message is "" (not nullish), so it is filtered out;
	// an object without message is JSON.stringify'd in its own key order.
	if warnings.String != `["{\"z\":1,\"a\":\"é\"}","plain"]` {
		t.Errorf("warnings = %s", warnings.String)
	}
	var preview sql.NullString
	if err := db.QueryRow(`SELECT text_preview FROM agent_op_trace_steps WHERE id = 'op_t1--m__2'`).Scan(&preview); err != nil {
		t.Fatal(err)
	}
	if preview.String != "héllo 😀 there" {
		t.Errorf("preview = %q", preview.String)
	}
	if r, ok := liveTurnEndReason(ctx, db, op, "t1--m"); !ok || r != "stop" {
		t.Errorf("live reason = %q %v", r, ok)
	}
	tick(5)
	norm := "stop"
	finalizeTrace(ctx, db, op, "t1--m", traceFinal{status: "completed", fallbackReason: "end_turn", fallbackNorm: &norm, fallbackSource: "finish"})
	expect(t, "finalized", opRow(t, db, "op_t1--m"), map[string]any{
		"status": "completed", "turn_end_reason": "stop", "turn_end_reason_source": "step", "duration_ms": int64(70),
		"ended_at": "2026-11-19T01:02:03.070Z",
	})
	// First terminal hook wins.
	finalizeTrace(ctx, db, op, "t1--m", traceFinal{status: "aborted", fallbackReason: "x", fallbackSource: "abort"})
	if s := opRow(t, db, "op_t1--m")["status"]; s != "completed" {
		t.Errorf("refinalized to %v", s)
	}
}

func TestTraceFinalizeFallbacks(t *testing.T) {
	db := traceTestDB(t)
	traceClock(t)
	ctx := context.Background()

	// No step: the fallback reason, with the last step's normalized reason.
	op := startTrace(ctx, db, "t--a", "t", "", "")
	norm := "stop"
	finalizeTrace(ctx, db, op, "t--a", traceFinal{status: "completed", fallbackReason: "end_turn", fallbackNorm: &norm, fallbackSource: "finish"})
	expect(t, "fallback", opRow(t, db, "op_t--a"), map[string]any{"model": nil, "provider_id": nil, "status": "completed",
		"turn_end_reason": "end_turn", "turn_end_reason_normalized": "stop", "turn_end_reason_source": "finish"})

	// No reason at all, errored: error / unrecorded.
	op = startTrace(ctx, db, "t--b", "t", "p", "m")
	op.noteError()
	finalizeTrace(ctx, db, op, "t--b", traceFinal{status: "completed"})
	expect(t, "unrecorded", opRow(t, db, "op_t--b"), map[string]any{"status": "error", "turn_end_reason": "unrecorded",
		"turn_end_reason_source": "unrecorded"})

	// Node's hook (a stop) stamped the row first: Go's finalize leaves it.
	op = startTrace(ctx, db, "t--c", "t", "p", "m")
	if _, err := db.Exec(`UPDATE agent_op_traces SET status = 'aborted', turn_end_reason = 'user', turn_end_reason_source = 'abort' WHERE id = 'op_t--c'`); err != nil {
		t.Fatal(err)
	}
	finalizeTrace(ctx, db, op, "t--c", traceFinal{status: "completed"})
	expect(t, "node won", opRow(t, db, "op_t--c"), map[string]any{"status": "aborted", "turn_end_reason": "user"})

	// The live reason falls back to a real reason on the row only.
	if _, ok := liveTurnEndReason(ctx, db, nil, "t--b"); ok {
		t.Error("unrecorded row gave a live reason")
	}
	if r, ok := liveTurnEndReason(ctx, db, nil, "t--a"); !ok || r != "end_turn" {
		t.Errorf("row reason = %q %v", r, ok)
	}

	// Re-attach seeds the counters from the row.
	op = startTrace(ctx, db, "t--d", "t", "p", "m")
	op.recordStep(ctx, json.RawMessage(`{"stepNumber":0,"finishReason":"stop","usage":{"inputTokens":3,"outputTokens":4}}`))
	op = startTrace(ctx, db, "t--d", "t", "p", "m")
	op.recordStep(ctx, json.RawMessage(`{"stepNumber":0,"finishReason":"stop","usage":{"inputTokens":5,"outputTokens":1}}`))
	expect(t, "reattach", opRow(t, db, "op_t--d"), map[string]any{"step_count": int64(2), "input_tokens": int64(8), "total_tokens": int64(13)})
}

func TestFinishTraceOutcome(t *testing.T) {
	db := traceTestDB(t)
	traceClock(t)
	ctx := context.Background()
	tr := &turn{r: &Runner{}, p: &nodebridge.TurnPrepareResponse{ThreadID: "t", TraceByGo: true}, ctx: ctx, storageID: "t--a"}
	tr.trace = startTrace(ctx, db, "t--a", "t", "p", "m")
	tr.trace.recordStep(ctx, json.RawMessage(`{"stepNumber":0,"finishReason":"stop","rawFinishReason":"end_turn","usage":{}}`))
	// The last step has no raw reason: the trace's live reason fills it.
	o := &nodebridge.TurnOutcome{MessageStorageID: "t--a", AllSteps: json.RawMessage(`[{"finishReason":"stop"}]`)}
	tr.finishTrace(o, "")
	if !o.TraceByGo || o.TurnEndReason == nil || *o.TurnEndReason != "end_turn" || !o.TurnEndReasonTraced {
		t.Fatalf("outcome = %v %v %v", o.TraceByGo, o.TurnEndReason, o.TurnEndReasonTraced)
	}
	expect(t, "completed", opRow(t, db, "op_t--a"), map[string]any{"status": "completed", "turn_end_reason": "end-turn", "turn_end_reason_source": "step"})

	// The watchdog: aborted with the reason, before finalizeTurn's completed.
	tr = &turn{r: &Runner{}, p: &nodebridge.TurnPrepareResponse{ThreadID: "t", TraceByGo: true}, ctx: ctx, storageID: "t--b"}
	tr.trace = startTrace(ctx, db, "t--b", "t", "p", "m")
	o = &nodebridge.TurnOutcome{MessageStorageID: "t--b", AllSteps: json.RawMessage(`[{"finishReason":"other","rawFinishReason":null}]`)}
	tr.finishTrace(o, "inactivity_timeout")
	// As Node's getLiveTurnEndReason did after finalizeTraceAborted: the row's
	// abort reason.
	if o.TurnEndReason == nil || *o.TurnEndReason != "inactivity_timeout" || !o.TurnEndReasonTraced {
		t.Errorf("reason = %v %v", o.TurnEndReason, o.TurnEndReasonTraced)
	}
	expect(t, "aborted", opRow(t, db, "op_t--b"), map[string]any{"status": "aborted", "turn_end_reason": "inactivity_timeout", "turn_end_reason_source": "abort"})
}

func TestTraceNormalizers(t *testing.T) {
	for in, want := range map[string]string{"": "", " TOOL_USE ": "tool-use", "function_call": "tool-calls", "EOS": "stop",
		"MAX_TOKENS": "length", "content_filtered": "content-filter", "end_turn": "end-turn"} {
		if got := normalizeTurnEndReason(in); got != want {
			t.Errorf("normalizeTurnEndReason(%q) = %q, want %q", in, got, want)
		}
	}
	for in, want := range map[string]string{" ": "", "openai.Chat": "openai", "plugin-plugin-x.responses": "x", "anthropic.messages.chat": "anthropic.messages", "plugin-": ""} {
		if got := normalizeTraceProviderID(in); got != want {
			t.Errorf("normalizeTraceProviderID(%q) = %q, want %q", in, got, want)
		}
	}
}

// recordError is agentTracingService.recordError over the wire error Node
// would rebuild: the name else 'Error', the message plus the cause chain
// (4 deep, 200 units each), sliced to 2000 units.
func TestTraceRecordError(t *testing.T) {
	db := traceTestDB(t)
	traceClock(t)
	ctx := context.Background()

	op := startTrace(ctx, db, "t--e", "t", "p", "m")
	te := &nodebridge.TurnError{Message: "terminated", Name: "TypeError", Cause: &nodebridge.TurnError{Message: "other side closed", Name: "SocketError",
		Code: "UND_ERR_SOCKET", Cause: &nodebridge.TurnError{Message: strings.Repeat("x", 250)}}}
	if !op.recordError(ctx, errors.New("terminated"), te) {
		t.Fatal("recordError did not write")
	}
	expect(t, "chain", opRow(t, db, "op_t--e"), map[string]any{"error_name": "TypeError",
		"error_message": "terminated ← SocketError [UND_ERR_SOCKET]: other side closed ← Error: " + strings.Repeat("x", 200)})

	op = startTrace(ctx, db, "t--f", "t", "p", "m")
	if !op.recordError(ctx, errors.New("x"), &nodebridge.TurnError{Message: strings.Repeat("é", 2100)}) {
		t.Fatal("recordError did not write")
	}
	expect(t, "nameless, sliced", opRow(t, db, "op_t--f"), map[string]any{"error_name": "Error", "error_message": strings.Repeat("é", 2000)})

	// A provider's in-stream error object: its name else 'Object', its
	// message else JSON.stringify (else '[object Object]'), no cause chain.
	for i, tc := range []struct{ raw, name, msg string }{
		{`{"message":"upstream blew up","type":"server_error"}`, "Object", "upstream blew up"},
		{`{"name":"Overloaded","message":"busy"}`, "Overloaded", "busy"},
		{`{"type":"server_error","code":"x","message":""}`, "Object", `{"type":"server_error","code":"x","message":""}`},
		{`{}`, "Object", "[object Object]"},
	} {
		id := "t--o" + string(rune('a'+i))
		op = startTrace(ctx, db, id, "t", "p", "m")
		obj, err := jsjson.Decode([]byte(tc.raw))
		if err != nil {
			t.Fatal(err)
		}
		if !op.recordError(ctx, obj, toTurnError(obj)) {
			t.Fatalf("%s: not written", tc.raw)
		}
		expect(t, tc.raw, opRow(t, db, "op_"+id), map[string]any{"error_name": tc.name, "error_message": tc.msg})
	}

	// A message-less Error and any other value are Node's.
	op = startTrace(ctx, db, "t--g", "t", "p", "m")
	if op.recordError(ctx, errors.New(""), &nodebridge.TurnError{Name: "AI_APICallError"}) {
		t.Error("message-less error written in Go")
	}
	if op.recordError(ctx, "a string", toTurnError("a string")) {
		t.Error("string written in Go")
	}
	t.Setenv("ALMA_NODE_TURN_ERROR_TRACE", "1")
	if op.recordError(ctx, errors.New("boom"), &nodebridge.TurnError{Message: "boom"}) {
		t.Error("kill switch: written in Go")
	}
	expect(t, "left to Node", opRow(t, db, "op_t--g"), map[string]any{"error_name": nil, "error_message": nil})
}
