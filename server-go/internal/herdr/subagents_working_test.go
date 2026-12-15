package herdr

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

func TestPaneExtrasPromotesIdlePaneWithActiveSubagents(t *testing.T) {
	dir := t.TempDir()
	home := filepath.Join(dir, "home")
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	clock := float64(now.UnixMilli())

	// Claude transcript in ~/.claude/projects/-repo/<uuid>.jsonl
	const claudeSess = "aaaa1111-1111-4111-8111-111111111111"
	claudeDir := filepath.Join(home, ".claude", "projects", "-repo")
	if err := os.MkdirAll(filepath.Join(claudeDir, claudeSess, "subagents"), 0o755); err != nil {
		t.Fatal(err)
	}
	claudeFile := filepath.Join(claudeDir, claudeSess+".jsonl")
	subMeta := filepath.Join(claudeDir, claudeSess, "subagents", "agent-a1.meta.json")
	subJSONL := filepath.Join(claudeDir, claudeSess, "subagents", "agent-a1.jsonl")
	ts := now.Add(-5 * time.Second).Format(time.RFC3339Nano)
	writeLines := func(path string, lines []map[string]any, mod time.Time) {
		var body []byte
		for _, l := range lines {
			b, _ := json.Marshal(l)
			body = append(body, b...)
			body = append(body, '\n')
		}
		if err := os.WriteFile(path, body, 0o644); err != nil {
			t.Fatal(err)
		}
		_ = os.Chtimes(path, mod, mod)
	}
	baseClaude := []map[string]any{
		{"type": "assistant", "uuid": "a1", "timestamp": ts, "message": map[string]any{"role": "assistant", "content": []any{
			map[string]any{"type": "tool_use", "id": "tu1", "name": "Agent", "input": map[string]any{"description": "Work", "prompt": "p", "run_in_background": true}},
		}}},
		{"type": "user", "uuid": "u1", "timestamp": ts, "message": map[string]any{"role": "user", "content": []any{
			map[string]any{"type": "tool_result", "tool_use_id": "tu1", "content": "Async agent launched"},
		}}, "toolUseResult": map[string]any{"isAsync": true, "status": "async_launched", "agentId": "a1"}},
		{"type": "assistant", "uuid": "a2", "timestamp": ts, "message": map[string]any{"role": "assistant", "stop_reason": "end_turn", "content": []any{
			map[string]any{"type": "text", "text": "Subagent is running."},
		}}},
	}
	writeLines(claudeFile, baseClaude, now.Add(-4*time.Second))
	_ = os.WriteFile(subMeta, []byte(`{"toolUseId":"tu1","finished":false}`), 0o644)
	_ = os.WriteFile(subJSONL, []byte("{}\n"), 0o644)
	_ = os.Chtimes(subJSONL, now.Add(-2*time.Second), now.Add(-2*time.Second))

	redecorates := 0
	var afterFns []func()
	readers := &PaneReaders{
		Home:       home,
		Getenv:     func(string) string { return "" },
		Now:        func() float64 { return clock },
		Redecorate: func() { redecorates++ },
		After:      func(_ float64, f func()) { afterFns = append(afterFns, f) },
	}
	extras := &PaneExtras{
		Asleep:           NewHerdrSleep("", nil),
		AsksPerson:       readers.AsksPerson,
		SubagentsRunning: readers.SubagentsRunning,
	}

	makePane := func(status string, sleeping bool, agent string) *jsonx.Object {
		p := obj(
			"pane_id", "hc:t1",
			"tab_id", "hc:tb1",
			"workspace_id", "hc:ws1",
			"cwd", "/repo",
			"agent", agent,
			"agent_status", status,
			"agent_session", obj("agent", "claude", "kind", "id", "value", claudeSess),
		)
		if sleeping {
			p.Set("sleeping", true)
		}
		return p
	}

	// 1. Main agent "done" + active background subagent -> promoted to "working",
	//    and RollUp propagates "working" to the tab and agents list.
	hub := &HubState{PaneExtras: extras.Extras}
	hub.SetOnline(true, nil)
	rawSnap := obj(
		"panes", []any{makePane("done", false, "claude")},
		"tabs", []any{obj("tab_id", "hc:tb1", "agent_status", "done")},
		"agents", []any{obj("pane_id", "hc:t1", "agent_status", "done")},
	)
	snap, _, _ := hub.Apply(rawSnap, clock)
	gotPane := objOf(asAnyList(snap.Val("panes"))[0])
	gotTab := objOf(asAnyList(snap.Val("tabs"))[0])
	if gotPane.Val("agent_status") != "working" || gotTab.Val("agent_status") != "working" {
		t.Fatalf("expected working promotion, pane=%v tab=%v", gotPane.Val("agent_status"), gotTab.Val("agent_status"))
	}
	if len(afterFns) == 0 {
		t.Fatal("expected redecorate timer armed while subagent runs")
	}

	// 2. Blocked ALWAYS wins over Working.
	if out := extras.Extras("hc:t1", makePane("blocked", false, "claude")); out != nil && out.Val("agent_status") == "working" {
		t.Fatalf("blocked pane must never be downgraded to working: %s", jsonx.MarshalString(out))
	}

	// 3. Usage limit blocked ALWAYS wins over Working.
	extrasWithLimit := &PaneExtras{
		Asleep:           NewHerdrSleep("", nil),
		SubagentsRunning: readers.SubagentsRunning,
		PaneHealth: func(string, *jsonx.Object) (*UsageLimitInfo, *DisconnectedInfo) {
			return &UsageLimitInfo{Message: "hit limit"}, nil
		},
	}
	if out := extrasWithLimit.Extras("hc:t1", makePane("done", false, "claude")); out == nil || out.Val("agent_status") != "blocked" || out.Val("blocked_kind") != "usage_limit" {
		t.Fatalf("usage_limit must win over active subagent, got %v", out)
	}

	// 4. Sleeping and non-agent panes are NEVER marked working.
	if out := extras.Extras("hc:t1", makePane("idle", true, "claude")); out != nil && out.Val("agent_status") == "working" {
		t.Fatalf("sleeping pane promoted to working: %s", jsonx.MarshalString(out))
	}
	if out := extras.Extras("hc:t1", makePane("idle", false, "")); out != nil && out.Val("agent_status") == "working" {
		t.Fatalf("non-agent pane promoted to working: %s", jsonx.MarshalString(out))
	}

	// 5. Once meta.json marks finished=true (and 3s passes), pane settles back to "done".
	_ = os.WriteFile(subMeta, []byte(`{"toolUseId":"tu1","finished":true}`), 0o644)
	clock += 3_000
	for _, fn := range afterFns {
		fn()
	}
	if redecorates == 0 {
		t.Fatal("expected redecorate callback to fire")
	}
	snap2, _, _ := hub.Apply(rawSnap, clock)
	if st := objOf(asAnyList(snap2.Val("panes"))[0]).Val("agent_status"); st != "done" {
		t.Fatalf("expected pane to return to done after meta finished=true, got %v", st)
	}

	// 6. Re-mark unfinished, then verify <task-notification> in parent transcript clears it.
	_ = os.WriteFile(subMeta, []byte(`{"toolUseId":"tu1","finished":false}`), 0o644)
	clock += 3_000
	withNotif := append(baseClaude, map[string]any{
		"type": "user", "uuid": "u_notif", "timestamp": now.Add(5 * time.Second).Format(time.RFC3339Nano),
		"message": map[string]any{"role": "user", "content": "<task-notification><tool-use-id>tu1</tool-use-id><task-id>a1</task-id><status>completed</status><summary>Agent \"Work\" done</summary></task-notification>"},
	})
	writeLines(claudeFile, withNotif, now.Add(5*time.Second))
	if out := extras.Extras("hc:t1", makePane("done", false, "claude")); out != nil && out.Val("agent_status") == "working" {
		t.Fatalf("expected task-notification to clear working, got %s", jsonx.MarshalString(out))
	}
}

func TestPaneReadersSubagentsRunningAgyPiCodex(t *testing.T) {
	dir := t.TempDir()
	home := filepath.Join(dir, "home")
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	clock := float64(now.UnixMilli())
	ts := now.Add(-5 * time.Second).Format(time.RFC3339Nano)

	// 1. agy transcript with invoke_subagent
	const agyMainID = "bbbb2222-2222-4222-8222-222222222222"
	const agySubID = "bbbb3333-3333-4333-8333-333333333333"
	agyDir := filepath.Join(dir, "agydata")
	agyFile := filepath.Join(agyDir, "brain", agyMainID, ".system_generated", "logs", "transcript.jsonl")
	if err := os.MkdirAll(filepath.Dir(agyFile), 0o755); err != nil {
		t.Fatal(err)
	}
	agyLines := `{"step_index":1,"type":"PLANNER_RESPONSE","created_at":"` + ts + `","tool_calls":[{"name":"invoke_subagent","args":{"Role":"Worker"}}]}` + "\n" +
		`{"step_index":2,"type":"GENERIC","created_at":"` + ts + `","status":"DONE","content":"{\"conversationId\":\"` + agySubID + `\"}"}` + "\n" +
		`{"step_index":3,"type":"PLANNER_RESPONSE","created_at":"` + ts + `","content":"Waiting."}` + "\n"
	_ = os.WriteFile(agyFile, []byte(agyLines), 0o644)
	_ = os.Chtimes(agyFile, now.Add(-3*time.Second), now.Add(-3*time.Second))

	// 2. pi transcript with subagents:record running (under ~/.pi/agent/sessions/)
	piDir := filepath.Join(home, ".pi", "agent", "sessions", "proj")
	if err := os.MkdirAll(piDir, 0o755); err != nil {
		t.Fatal(err)
	}
	piFile := filepath.Join(piDir, "pi-main.jsonl")
	piLines := `{"type":"session","id":"s-pi"}` + "\n" +
		`{"type":"custom","customType":"subagents:record","timestamp":` + jsonx.FormatNumber(clock-5_000) + `,"data":{"id":"ag1","status":"running","startedAt":` + jsonx.FormatNumber(clock-5_000) + `}}` + "\n"
	_ = os.WriteFile(piFile, []byte(piLines), 0o644)
	_ = os.Chtimes(piFile, now.Add(-3*time.Second), now.Add(-3*time.Second))

	// 3. codex transcript with spawn_agent
	const codexMainID = "cccc4444-4444-4444-8444-444444444444"
	const codexSubID = "cccc5555-5555-4555-8555-555555555555"
	codexDir := filepath.Join(home, ".codex", "sessions", "2026", "12", "15")
	if err := os.MkdirAll(codexDir, 0o755); err != nil {
		t.Fatal(err)
	}
	codexFile := filepath.Join(codexDir, "rollout-2026-12-15T12-00-00-"+codexMainID+".jsonl")
	codexLines := `{"type":"session_meta","payload":{"id":"` + codexMainID + `","cwd":"/repo"}}` + "\n" +
		`{"type":"response_item","timestamp":"` + ts + `","payload":{"type":"function_call","name":"spawn_agent","call_id":"c1","arguments":"{}"}}` + "\n" +
		`{"type":"response_item","timestamp":"` + ts + `","payload":{"type":"function_call_output","call_id":"c1","output":"{\"agent_id\":\"` + codexSubID + `\"}"}}` + "\n"
	_ = os.WriteFile(codexFile, []byte(codexLines), 0o644)
	_ = os.Chtimes(codexFile, now.Add(-3*time.Second), now.Add(-3*time.Second))

	readers := &PaneReaders{
		Home: home,
		Getenv: func(k string) string {
			if k == "ANTIGRAVITY_APP_DATA_DIR" {
				return agyDir
			}
			return ""
		},
		Now:   func() float64 { return clock },
		After: func(float64, func()) {},
	}
	extras := &PaneExtras{
		Asleep:           NewHerdrSleep("", nil),
		AgyTurnOf:        readers.AgyTurnOf,
		SubagentsRunning: readers.SubagentsRunning,
	}

	agyPane := obj("pane_id", "hc:agy1", "agent", "agy", "agent_status", "idle", "agent_session", obj("agent", "agy", "kind", "id", "value", agyMainID))
	if out := extras.Extras("hc:agy1", agyPane); out == nil || out.Val("agent_status") != "working" {
		t.Fatalf("agy idle with active invoke_subagent should be working, got %v", out)
	}

	piPane := obj("pane_id", "hc:pi1", "agent", "pi", "agent_status", "done", "agent_session", obj("agent", "pi", "kind", "path", "value", piFile))
	if out := extras.Extras("hc:pi1", piPane); out == nil || out.Val("agent_status") != "working" {
		t.Fatalf("pi done with active subagents:record should be working, got %v", out)
	}

	codexPane := obj("pane_id", "hc:cx1", "agent", "codex", "agent_status", "done", "agent_session", obj("agent", "codex", "kind", "id", "value", codexMainID))
	if out := extras.Extras("hc:cx1", codexPane); out == nil || out.Val("agent_status") != "working" {
		t.Fatalf("codex done with active spawn_agent should be working, got %v", out)
	}

	// Subagent rollout finishes -> codex returns to done (not working).
	subRollout := filepath.Join(codexDir, "rollout-2026-12-15T12-00-01-"+codexSubID+".jsonl")
	_ = os.WriteFile(subRollout, []byte(`{"type":"event_msg","payload":{"type":"task_complete"}}`+"\n"), 0o644)
	_ = os.Chtimes(subRollout, now.Add(-1*time.Second), now.Add(-1*time.Second))
	clock += 3_000
	if out := extras.Extras("hc:cx1", codexPane); out != nil && out.Val("agent_status") == "working" {
		t.Fatalf("codex with completed subagent rollout should settle, got %v", out)
	}
}
