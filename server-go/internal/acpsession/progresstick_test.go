package acpsession

import "testing"

// Discord: xiaoyumuxi — a bare elapsed-time tick opened a nameless tool row.
func TestIsProgressTick(t *testing.T) {
	tick := map[string]any{
		"sessionUpdate": "tool_call_update",
		"toolCallId":    "toolu_01BFopsyFt2Muax6D6jMj6Pc",
		"status":        "in_progress",
		"_meta":         map[string]any{"claudeCode": map[string]any{"toolName": "Bash", "toolResponse": map[string]any{"elapsedTimeSeconds": 30.0}}},
	}
	if !IsProgressTick(tick) {
		t.Fatal("bare in_progress update is a tick")
	}
	with := func(k string, v any) map[string]any {
		m := map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": "t1", "status": "in_progress"}
		m[k] = v
		return m
	}
	for name, u := range map[string]any{
		"title":     with("title", "Bash"),
		"rawInput":  with("rawInput", map[string]any{"command": "ls"}),
		"content":   with("content", []any{map[string]any{"type": "content"}}),
		"completed": with("status", "completed"),
		"failed":    with("status", "failed"),
		"tool_call": map[string]any{"sessionUpdate": "tool_call", "toolCallId": "t1"},
		"isAsync":   with("_meta", map[string]any{"claudeCode": map[string]any{"toolResponse": map[string]any{"isAsync": true}}}),
		"nil":       nil,
	} {
		if IsProgressTick(u) {
			t.Fatalf("%s: kept out as a tick", name)
		}
	}
}
