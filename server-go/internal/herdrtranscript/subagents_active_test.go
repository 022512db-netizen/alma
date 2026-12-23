package herdrtranscript

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func jsLine(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func TestClaudePendingSubagentsLifecycle(t *testing.T) {
	dir := t.TempDir()
	session := filepath.Join(dir, "sess-1.jsonl")
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	nowMS := float64(now.UnixMilli())
	tLaunch := now.Add(-10 * time.Second).Format(time.RFC3339Nano)
	tOld := now.Add(-45 * time.Minute).Format(time.RFC3339Nano)

	launchLines := []string{
		jsLine(map[string]any{
			"type": "assistant", "uuid": "a1", "timestamp": tLaunch,
			"message": map[string]any{"role": "assistant", "content": []any{
				map[string]any{"type": "tool_use", "id": "tu_agent", "name": "Agent", "input": map[string]any{"description": "Explore", "prompt": "p", "run_in_background": true}},
			}},
		}),
		jsLine(map[string]any{
			"type": "user", "uuid": "u1", "timestamp": tLaunch,
			"message":       map[string]any{"role": "user", "content": []any{map[string]any{"type": "tool_result", "tool_use_id": "tu_agent", "content": "Async agent launched. agentId: ag42"}}},
			"toolUseResult": map[string]any{"isAsync": true, "status": "async_launched", "agentId": "ag42"},
		}),
		jsLine(map[string]any{
			"type": "assistant", "uuid": "a2", "timestamp": tLaunch,
			"message": map[string]any{"role": "assistant", "stop_reason": "end_turn", "content": []any{map[string]any{"type": "text", "text": "Waiting for subagent."}}},
		}),
	}

	pending := ParsePendingSubagents(Claude, launchLines, nowMS)
	if len(pending) != 1 || pending[0].CallID != "tu_agent" || pending[0].AgentID != "ag42" {
		t.Fatalf("pending = %+v", pending)
	}
	if !HasLivePendingSubagents(Claude, session, pending, nowMS, SubagentCheckOpts{}) {
		t.Fatal("expected live background subagent without subagents dir within stale window")
	}

	// Background Bash completion must NOT clear the active Agent subagent.
	bashNotif := jsLine(map[string]any{
		"type": "user", "uuid": "u_bash", "timestamp": tLaunch,
		"message": map[string]any{"role": "user", "content": "<task-notification>\n<task-id>bash1</task-id>\n<status>completed</status>\n<summary>Background command \"go test\" completed</summary>\n</task-notification>"},
	})
	if got := ParsePendingSubagents(Claude, append(append([]string{}, launchLines...), bashNotif), nowMS); len(got) != 1 {
		t.Fatalf("bash notification cleared Agent subagent: %+v", got)
	}

	// Matching <task-notification> by tool-use-id clears it cleanly.
	doneNotif := jsLine(map[string]any{
		"type": "user", "uuid": "u_done", "timestamp": tLaunch,
		"message": map[string]any{"role": "user", "content": "<task-notification>\n<task-id>ag42</task-id>\n<tool-use-id>tu_agent</tool-use-id>\n<status>completed</status>\n<summary>Agent \"Explore\" finished</summary>\n</task-notification>"},
	})
	if got := ParsePendingSubagents(Claude, append(append([]string{}, launchLines...), doneNotif), nowMS); len(got) != 0 {
		t.Fatalf("expected completion to clear subagent, got %+v", got)
	}

	// An agent that ended while the turn was still going is told in a
	// queued_command attachment, never a user message (Discord: Ian).
	midTurn := jsLine(map[string]any{
		"type": "attachment", "timestamp": tLaunch,
		"attachment": map[string]any{
			"type": "queued_command", "commandMode": "task-notification",
			"prompt": "<task-notification>\n<task-id>ag42</task-id>\n<tool-use-id>tu_agent</tool-use-id>\n<status>completed</status>\n</task-notification>",
		},
	})
	if got := ParsePendingSubagents(Claude, append(append([]string{}, launchLines...), midTurn), nowMS); len(got) != 0 {
		t.Fatalf("queued_command notification did not clear Agent subagent: %+v", got)
	}
	hook := jsLine(map[string]any{
		"type": "attachment", "timestamp": tLaunch,
		"attachment": map[string]any{"type": "hook_success", "content": "<task-notification><tool-use-id>tu_agent</tool-use-id></task-notification>"},
	})
	if got := ParsePendingSubagents(Claude, append(append([]string{}, launchLines...), hook), nowMS); len(got) != 1 {
		t.Fatalf("a hook attachment cleared Agent subagent: %+v", got)
	}

	// Sidecar meta.json + jsonl checks: fresh -> alive, finished -> dead, stale -> dead.
	subDir := filepath.Join(dir, "sess-1", "subagents")
	if err := os.MkdirAll(subDir, 0o755); err != nil {
		t.Fatal(err)
	}
	metaFile := filepath.Join(subDir, "agent-ag42.meta.json")
	subJSONL := filepath.Join(subDir, "agent-ag42.jsonl")
	_ = os.WriteFile(metaFile, []byte(`{"toolUseId":"tu_agent","finished":false}`), 0o644)
	_ = os.WriteFile(subJSONL, []byte("{}\n"), 0o644)
	_ = os.Chtimes(subJSONL, now.Add(-5*time.Second), now.Add(-5*time.Second))
	if !HasLivePendingSubagents(Claude, session, pending, nowMS, SubagentCheckOpts{}) {
		t.Fatal("expected alive with fresh meta+jsonl")
	}

	// Stale jsonl (> 30m) is settled.
	_ = os.Chtimes(subJSONL, now.Add(-35*time.Minute), now.Add(-35*time.Minute))
	if HasLivePendingSubagents(Claude, session, pending, nowMS, SubagentCheckOpts{}) {
		t.Fatal("expected stale subagent jsonl not to stay alive")
	}

	// Explicitly finished meta settles even with fresh jsonl.
	_ = os.Chtimes(subJSONL, now.Add(-1*time.Second), now.Add(-1*time.Second))
	_ = os.WriteFile(metaFile, []byte(`{"toolUseId":"tu_agent","finished":true}`), 0o644)
	if HasLivePendingSubagents(Claude, session, pending, nowMS, SubagentCheckOpts{}) {
		t.Fatal("expected finished meta not to stay alive")
	}

	// Stale launch without subagents dir is also bounded by SubagentStale.
	oldPending := []PendingSubagent{{Kind: "claude_bg", CallID: "tu_old", LaunchedAtMS: timestampMS(tOld, 0)}}
	if HasLivePendingSubagents(Claude, filepath.Join(dir, "no-dir.jsonl"), oldPending, nowMS, SubagentCheckOpts{}) {
		t.Fatal("expected old launch without subagents dir to expire")
	}

	// Failed tool_result (is_error: true) must NOT register a pending subagent.
	errLines := []string{
		launchLines[0],
		jsLine(map[string]any{
			"type": "user", "uuid": "u_err", "timestamp": tLaunch,
			"message":       map[string]any{"role": "user", "content": []any{map[string]any{"type": "tool_result", "tool_use_id": "tu_agent", "is_error": true, "content": "failed"}}},
			"toolUseResult": map[string]any{"isAsync": true},
		}),
	}
	if got := ParsePendingSubagents(Claude, errLines, nowMS); len(got) != 0 {
		t.Fatalf("error launch registered pending subagent: %+v", got)
	}
}

func TestClaudeTeammatesLifecycle(t *testing.T) {
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	nowMS := float64(now.UnixMilli())
	ts := now.Add(-5 * time.Second).Format(time.RFC3339Nano)

	lines := []string{
		jsLine(map[string]any{
			"type": "assistant", "uuid": "a1", "timestamp": ts,
			"message": map[string]any{"role": "assistant", "content": []any{
				map[string]any{"type": "tool_use", "id": "tu_tm", "name": "Agent", "input": map[string]any{"team_name": "alpha", "name": "researcher", "prompt": "dig"}},
			}},
		}),
		jsLine(map[string]any{
			"type": "user", "uuid": "u1", "timestamp": ts,
			"message":       map[string]any{"role": "user", "content": []any{map[string]any{"type": "tool_result", "tool_use_id": "tu_tm", "content": "spawned"}}},
			"toolUseResult": map[string]any{"status": "teammate_spawned", "name": "researcher"},
		}),
	}
	pending := ParsePendingSubagents(Claude, lines, nowMS)
	if len(pending) != 1 || pending[0].Kind != "claude_teammate" || pending[0].Name != "researcher" {
		t.Fatalf("pending = %+v", pending)
	}
	if !HasLivePendingSubagents(Claude, "", pending, nowMS, SubagentCheckOpts{}) {
		t.Fatal("expected active teammate")
	}

	// idle_notification clears the teammate.
	idle := jsLine(map[string]any{
		"type": "user", "uuid": "u2", "timestamp": ts,
		"message": map[string]any{"role": "user", "content": "<teammate-message teammate_id=\"researcher\">\n{\"type\":\"idle_notification\",\"from\":\"researcher\"}\n</teammate-message>"},
	})
	if got := ParsePendingSubagents(Claude, append(append([]string{}, lines...), idle), nowMS); len(got) != 0 {
		t.Fatalf("idle_notification did not clear teammate: %+v", got)
	}
}

func TestPiPendingSubagentsLifecycle(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	nowMS := float64(now.UnixMilli())
	subFile := filepath.Join(dir, "child.jsonl")
	_ = os.WriteFile(subFile, []byte("{}\n"), 0o644)
	_ = os.Chtimes(subFile, now.Add(-5*time.Second), now.Add(-5*time.Second))

	running := []string{
		jsLine(map[string]any{
			"type": "message", "id": "r1", "timestamp": nowMS - 10_000,
			"message": map[string]any{"role": "toolResult", "toolCallId": "c1", "details": map[string]any{"agentId": "ag1", "status": "background"}},
		}),
		jsLine(map[string]any{
			"type": "custom", "customType": "subagents:record", "timestamp": nowMS - 9_000,
			"data": map[string]any{"id": "ag1", "status": "running", "startedAt": nowMS - 10_000, "sessionFile": subFile},
		}),
	}
	pending := ParsePendingSubagents(Pi, running, nowMS)
	if len(pending) != 1 || pending[0].AgentID != "ag1" {
		t.Fatalf("pending = %+v", pending)
	}
	if !HasLivePendingSubagents(Pi, "", pending, nowMS, SubagentCheckOpts{}) {
		t.Fatal("expected running pi subagent alive")
	}

	// Completed record clears it.
	done := append(append([]string{}, running...), jsLine(map[string]any{
		"type": "custom", "customType": "subagents:record", "timestamp": nowMS - 1_000,
		"data": map[string]any{"id": "ag1", "status": "completed", "sessionFile": subFile},
	}))
	if got := ParsePendingSubagents(Pi, done, nowMS); len(got) != 0 {
		t.Fatalf("completed pi record did not clear: %+v", got)
	}

	// Stale child file expires.
	_ = os.Chtimes(subFile, now.Add(-40*time.Minute), now.Add(-40*time.Minute))
	if HasLivePendingSubagents(Pi, "", pending, nowMS, SubagentCheckOpts{}) {
		t.Fatal("stale pi subagent file should not stay alive")
	}
}

func TestAgyPendingSubagentsLifecycle(t *testing.T) {
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	nowMS := float64(now.UnixMilli())
	ts := now.Add(-5 * time.Second).Format(time.RFC3339Nano)

	lines := []string{
		jsLine(map[string]any{
			"step_index": 1, "type": "PLANNER_RESPONSE", "created_at": ts,
			"tool_calls": []any{map[string]any{"name": "invoke_subagent", "args": map[string]any{"Role": "Researcher"}}},
		}),
		jsLine(map[string]any{
			"step_index": 2, "type": "GENERIC", "created_at": ts, "status": "DONE",
			"content": `Subagent started. {"conversationId":"sub-conv-99"}`,
		}),
		jsLine(map[string]any{
			"step_index": 3, "type": "PLANNER_RESPONSE", "created_at": ts,
			"content": "Subagent launched, waiting for report.",
		}),
	}
	pending := ParsePendingSubagents(Agy, lines, nowMS)
	if len(pending) != 1 || pending[0].AgentID != "sub-conv-99" {
		t.Fatalf("pending = %+v", pending)
	}
	if !HasLivePendingSubagents(Agy, "", pending, nowMS, SubagentCheckOpts{}) {
		t.Fatal("expected agy subagent alive")
	}

	// Message from subagent clears it.
	msg := jsLine(map[string]any{
		"step_index": 4, "type": "SYSTEM_MESSAGE", "created_at": ts,
		"content": "[Message] timestamp=" + ts + " sender=sub-conv-99 content=All done!",
	})
	if got := ParsePendingSubagents(Agy, append(append([]string{}, lines...), msg), nowMS); len(got) != 0 {
		t.Fatalf("subagent message did not clear agy pending: %+v", got)
	}

	// Server restart notice clears all.
	restart := jsLine(map[string]any{
		"step_index": 4, "type": "SYSTEM_MESSAGE", "created_at": ts,
		"content": agyRestarted + " due to server restart.",
	})
	if got := ParsePendingSubagents(Agy, append(append([]string{}, lines...), restart), nowMS); len(got) != 0 {
		t.Fatalf("restart notice did not clear agy pending: %+v", got)
	}

	// Rewind past step 1 drops the rolled-back launch.
	rewound := append(append([]string{}, lines...), jsLine(map[string]any{
		"step_index": 1, "type": "PLANNER_RESPONSE", "created_at": ts, "content": "Never mind.",
	}))
	if got := ParsePendingSubagents(Agy, rewound, nowMS); len(got) != 0 {
		t.Fatalf("rewind did not drop rolled-back agy subagent: %+v", got)
	}
}

// agy writes each argument as JSON text, so a string has quotes of its own:
// an agent written to is the one that answers, and one killed is gone
// (Discord: eon lee — a finished session said Working for up to 30 minutes).
func TestAgyPendingSubagentsQuotedArgs(t *testing.T) {
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	nowMS := float64(now.UnixMilli())
	ts := now.Format(time.RFC3339Nano)
	step := 0
	line := func(m map[string]any) string {
		step++
		m["step_index"], m["created_at"] = step, ts
		return jsLine(m)
	}
	call := func(name string, args map[string]any, result string) []string {
		return []string{
			line(map[string]any{"type": "PLANNER_RESPONSE", "tool_calls": []any{map[string]any{"name": name, "args": args}}}),
			line(map[string]any{"type": "GENERIC", "status": "DONE", "content": result}),
		}
	}
	says := func(id string) string {
		return line(map[string]any{"type": "SYSTEM_MESSAGE", "content": "[Message] timestamp=" + ts + " sender=" + id + " content=Done"})
	}
	check := func(when string, lines []string, want ...string) {
		t.Helper()
		var got []string
		for _, p := range ParsePendingSubagents(Agy, lines, nowMS) {
			got = append(got, p.AgentID)
		}
		if strings.Join(got, ",") != strings.Join(want, ",") {
			t.Fatalf("%s: pending %q, want %q", when, got, want)
		}
	}
	lines := append(call("invoke_subagent", nil, `{"conversationId":"8d5e"}`), says("8d5e"))
	check("answered", lines)
	lines = append(lines, call("send_message", map[string]any{"Recipient": `"8d5e"`, "Message": `"more"`}, "Message sent")...)
	check("written to", lines, "8d5e")
	check("answered again", append(lines[:len(lines):len(lines)], says("8d5e")))
	check("killed", append(lines[:len(lines):len(lines)], call("manage_subagents", map[string]any{"Action": `"kill"`, "ConversationIds": `["8d5e"]`}, "ok")...))
	// Stopped without a message of its own: agy's notices, sender=system.
	for _, notice := range []string{
		`Subagent "8d5e" has been explicitly canceled by the user and will be idle until you send a message to it directly.`,
		`Subagent 8d5e has gone idle. This was the subagent's most recent response: Done`,
		`Subagent Researcher (8d5e) went idle without reporting anything back. Check its work, or send it a message at that id asking it to report back.`,
	} {
		check(notice, append(lines[:len(lines):len(lines)], line(map[string]any{
			"type": "SYSTEM_MESSAGE", "content": "[Message] timestamp=" + ts + " sender=system priority=MESSAGE_PRIORITY_LOW content=" + notice})))
	}
	check("another one idle", append(lines[:len(lines):len(lines)], line(map[string]any{
		"type": "SYSTEM_MESSAGE", "content": "[Message] timestamp=" + ts + " sender=system priority=MESSAGE_PRIORITY_LOW content=Subagent 77aa has gone idle."})), "8d5e")
	check("all killed", append(lines[:len(lines):len(lines)], call("manage_subagents", map[string]any{"Action": `"kill_all"`}, "ok")...))

	// In an agent's own session, the report to the one that launched it.
	step = -1
	own := append([]string{says("a7f5")}, call("send_message", map[string]any{"Recipient": `"a7f5"`}, "Message sent")...)
	check("reported to its parent", own)
}

func TestCodexPendingSubagentsLifecycle(t *testing.T) {
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	nowMS := float64(now.UnixMilli())
	ts := now.Add(-5 * time.Second).Format(time.RFC3339Nano)

	lines := []string{
		jsLine(map[string]any{
			"type": "response_item", "timestamp": ts,
			"payload": map[string]any{"type": "function_call", "name": "spawn_agent", "call_id": "fc_1", "arguments": `{"message":"check tests"}`},
		}),
		jsLine(map[string]any{
			"type": "response_item", "timestamp": ts,
			"payload": map[string]any{"type": "function_call_output", "call_id": "fc_1", "output": `{"agent_id":"codex-sub-1"}`},
		}),
	}
	pending := ParsePendingSubagents(Codex, lines, nowMS)
	if len(pending) != 1 || pending[0].AgentID != "codex-sub-1" {
		t.Fatalf("pending = %+v", pending)
	}
	if !HasLivePendingSubagents(Codex, "", pending, nowMS, SubagentCheckOpts{}) {
		t.Fatal("expected codex subagent alive")
	}

	// close_agent clears it.
	closed := append(append([]string{}, lines...), jsLine(map[string]any{
		"type": "response_item", "timestamp": ts,
		"payload": map[string]any{"type": "function_call", "name": "close_agent", "call_id": "fc_2", "arguments": `{"id":"codex-sub-1"}`},
	}))
	if got := ParsePendingSubagents(Codex, closed, nowMS); len(got) != 0 {
		t.Fatalf("close_agent did not clear codex pending: %+v", got)
	}

	// <subagent_notification> with completed status clears it.
	notif := append(append([]string{}, lines...), jsLine(map[string]any{
		"type": "response_item", "timestamp": ts,
		"payload": map[string]any{
			"type": "message", "role": "user",
			"content": []any{map[string]any{"type": "input_text", "text": `<subagent_notification>{"agent_id":"codex-sub-1","status":{"completed":"ok"}}</subagent_notification>`}},
		},
	}))
	if got := ParsePendingSubagents(Codex, notif, nowMS); len(got) != 0 {
		t.Fatalf("subagent_notification did not clear codex pending: %+v", got)
	}
}
