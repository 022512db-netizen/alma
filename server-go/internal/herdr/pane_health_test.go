package herdr

import (
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/routetest"
)

func TestParseScreenUsageLimitCodex(t *testing.T) {
	loc := time.FixedZone("CST", 8*3600)
	now := time.Date(2026, 12, 15, 13, 0, 0, 0, loc)

	screen := "" +
		"› refactor the model picker\n" +
		"\n" +
		"■ You've hit your usage limit. Upgrade to Plus to continue using Codex\n" +
		"(https://chatgpt.com/explore/plus), or try again at 3:06 PM.\n" +
		"\n" +
		"› \n"

	ul := ParseScreenUsageLimit(screen, now)
	if ul == nil {
		t.Fatalf("expected Codex usage limit to be detected")
	}
	if ul.ResetText != "3:06 PM" {
		t.Errorf("ResetText = %q, want %q", ul.ResetText, "3:06 PM")
	}
	wantAt := time.Date(2026, 12, 15, 15, 6, 0, 0, loc).UnixMilli()
	if ul.ResetAt != wantAt {
		t.Errorf("ResetAt = %d (%v), want %d (%v)", ul.ResetAt, time.UnixMilli(ul.ResetAt).In(loc), wantAt, time.UnixMilli(wantAt).In(loc))
	}
}

func TestParseScreenUsageLimitIgnoresNormalProse(t *testing.T) {
	now := time.Date(2026, 12, 15, 13, 0, 0, 0, time.UTC)
	screen := "" +
		"› explain how usage limit detection works\n" +
		"\n" +
		"Alma checks for usage limit banners at the end of a turn and parses\n" +
		"the reset timestamp so the user can schedule a retry.\n" +
		"\n" +
		"› \n"
	if ul := ParseScreenUsageLimit(screen, now); ul != nil {
		t.Fatalf("ordinary prose must not trigger usage limit: got %+v", ul)
	}
}

func TestParseScreenDisconnectedCodexWindows(t *testing.T) {
	screen := "" +
		"Working on tests...\n" +
		"Disconnected from this task. Any running work continues.\n" +
		"To reconnect, run: codex resume 019a5e2c-1111-7222-8333-944455556666\n" +
		"PS C:\\Users\\tester\\repo> \n"

	disc := ParseScreenDisconnected(screen)
	if disc == nil {
		t.Fatalf("expected Codex disconnected state on Windows PowerShell prompt")
	}
	if disc.Agent != "codex" || disc.SessionID != "019a5e2c-1111-7222-8333-944455556666" {
		t.Errorf("got agent=%q session=%q", disc.Agent, disc.SessionID)
	}
	if disc.Command != "codex resume 019a5e2c-1111-7222-8333-944455556666" {
		t.Errorf("Command = %q", disc.Command)
	}
}

func TestParseScreenDisconnectedRequiresShellPrompt(t *testing.T) {
	// Still inside the TUI (no shell prompt at the bottom): must not trigger.
	screen := "" +
		"Mentioned earlier: To reconnect, run: codex resume 019a5e2c-1111\n" +
		"All tests passed.\n"
	if disc := ParseScreenDisconnected(screen); disc != nil {
		t.Fatalf("must not trigger disconnected without trailing shell prompt: %+v", disc)
	}
}

func TestTranscriptUsageLimitClaudeAndPi(t *testing.T) {
	now := time.Date(2026, 12, 15, 1, 0, 0, 0, time.UTC)

	claudeLines := []string{
		`{"type":"user","message":{"role":"user","content":"run tests"}}`,
		`{"type":"assistant","isApiErrorMessage":true,"apiError":"usage_limit_reached","error":"rate_limit","apiErrorStatus":429,"quotaLimits":{"status":"rejected","resetsAt":1797282000},"message":{"model":"<synthetic>","role":"assistant","content":[{"type":"text","text":"You've hit your weekly limit · resets 5am (Asia/Shanghai)"}]}}`,
	}
	ul := TranscriptUsageLimit("claude", claudeLines, now)
	if ul == nil {
		t.Fatalf("expected Claude synthetic usage limit")
	}
	if ul.ResetAt != 1797282000*1000 {
		t.Errorf("ResetAt = %d, want %d", ul.ResetAt, int64(1797282000)*1000)
	}

	// Once a subsequent user prompt arrives, the old usage limit clears.
	claudeAfter := append(append([]string(nil), claudeLines...), `{"type":"user","message":{"role":"user","content":"continue"}}`)
	if got := TranscriptUsageLimit("claude", claudeAfter, now); got != nil {
		t.Fatalf("expected limit to clear after new user message, got %+v", got)
	}

	// pi/omp error stopReason with 429 rate limit.
	piLines := []string{
		`{"type":"message","message":{"role":"user","content":"hello"}}`,
		`{"type":"message","message":{"role":"assistant","stopReason":"error","errorMessage":"429 Rate limit exceeded, try again in 15 minutes"}}`,
	}
	piUL := TranscriptUsageLimit("pi", piLines, now)
	if piUL == nil || piUL.ResetAt <= now.UnixMilli() {
		t.Fatalf("expected pi rate limit with future ResetAt, got %+v", piUL)
	}
}

func TestListWorkspacesReportsUsageLimitedAndDisconnected(t *testing.T) {
	raw, err := jsonx.Parse([]byte(`{
		"workspaces": [{"workspace_id": "w1", "label": "app", "worktree": {"repo_root": "/repo"}}],
		"tabs": [{"tab_id": "t1", "workspace_id": "w1", "label": "Codex 1"}, {"tab_id": "t2", "workspace_id": "w1", "label": "Codex 2"}],
		"panes": [
			{"pane_id": "hc:p1", "workspace_id": "w1", "tab_id": "t1", "agent": "codex", "agent_status": "blocked", "blocked_kind": "usage_limit", "usage_limit": {"message": "You've hit your usage limit.", "reset_text": "3:06 PM"}},
			{"pane_id": "hc:p2", "workspace_id": "w1", "tab_id": "t2", "agent": "codex", "agent_status": "blocked", "blocked_kind": "disconnected", "disconnected": {"agent": "codex", "session_id": "s123", "command": "codex resume s123"}}
		]
	}`))
	if err != nil {
		t.Fatal(err)
	}
	snap, ok := parseSnap(raw)
	if !ok {
		t.Fatal("parseSnap failed")
	}
	ws := listWorkspaces(snap)
	if len(ws) != 1 || len(ws[0].chats) != 2 {
		t.Fatalf("unexpected workspaces: %+v", ws)
	}
	if ws[0].chats[0].status != "usage_limited" {
		t.Errorf("pane 1 status = %q, want usage_limited", ws[0].chats[0].status)
	}
	if ws[0].chats[1].status != "disconnected" {
		t.Errorf("pane 2 status = %q, want disconnected", ws[0].chats[1].status)
	}
}

func TestResumeSchedulerArmsAndCancels(t *testing.T) {
	now := time.Date(2026, 12, 15, 13, 0, 0, 0, time.UTC)
	redecorated := 0
	rs := &ResumeScheduler{
		Redecorate: func() { redecorated++ },
		Now:        func() time.Time { return now },
	}
	defer rs.StopAll()

	info := rs.Schedule("hc:p1", now.Add(5*time.Minute).UnixMilli(), "Continue")
	if info.Text != "Continue" || rs.Get("hc:p1") == nil {
		t.Fatalf("expected scheduled resume, got %+v", info)
	}
	if !rs.Cancel("hc:p1") || rs.Get("hc:p1") != nil {
		t.Fatalf("expected scheduled resume to cancel")
	}
	if redecorated < 2 {
		t.Errorf("expected redecorate on schedule & cancel, got %d", redecorated)
	}
}

func TestPaneReadersHealthAndExtras(t *testing.T) {
	now := float64(time.Date(2026, 12, 15, 13, 0, 0, 0, time.UTC).UnixMilli())
	screens := map[string]string{
		"hc:disc":  "Disconnected from this task. Any running work continues. To reconnect, run: codex resume 019d80e0-5c11-7d53-9bb5-c3c74d5a1234\nPS C:\\Users\\Administrator\\work>",
		"hc:sleep": "To continue this session, run codex resume 019d80e0-5c11-7d53-9bb5-c3c74d5a9999\nPS C:\\Users\\Administrator\\work>",
		"hc:lim":   "■ You've hit your usage limit. Upgrade to Pro, visit https://chatgpt.com/codex/settings/usage to purchase more credits or try again at 3:06 PM.\n› ",
	}
	redecorated := 0
	readers := &PaneReaders{
		EnableHealth: true,
		Now:          func() float64 { return now },
		Spawn:        func(f func()) { f() },
		Redecorate:   func() { redecorated++ },
		Call: func(method string, params any, _ time.Duration) (any, error) {
			if method != "pane.read" {
				t.Fatalf("unexpected call %s", method)
			}
			id, _ := objOf(params).Val("pane_id").(string)
			return obj("read", obj("text", screens[id])), nil
		},
	}
	extras := &PaneExtras{Asleep: NewHerdrSleep("", nil), PaneHealth: readers.PaneHealth}

	// 1. Disconnected Codex pane on Windows PowerShell.
	rawDisc := obj("pane_id", "hc:disc", "agent", "codex", "agent_status", "idle")
	_ = extras.Extras("hc:disc", rawDisc)
	outDisc := extras.Extras("hc:disc", rawDisc)
	if outDisc.Val("agent_status") != "blocked" || outDisc.Val("blocked_kind") != "disconnected" {
		t.Fatalf("expected disconnected blocked pane, got %v", outDisc)
	}
	discObj := objOf(outDisc.Val("disconnected"))
	if discObj == nil || discObj.Val("session_id") != "019d80e0-5c11-7d53-9bb5-c3c74d5a1234" {
		t.Fatalf("unexpected disconnected payload: %v", outDisc.Val("disconnected"))
	}

	// 2. Intentionally sleeping pane must NOT be misclassified as disconnected.
	rawSleep := obj("pane_id", "hc:sleep", "agent", "codex", "agent_status", "idle", "sleeping", true)
	if outSleep := extras.Extras("hc:sleep", rawSleep); outSleep != nil && outSleep.Val("blocked_kind") != nil {
		t.Fatalf("sleeping pane must not be marked disconnected, got %v", outSleep)
	}

	// 3. Usage-limited Codex pane reports blocked_kind=usage_limit.
	rawLim := obj("pane_id", "hc:lim", "agent", "codex", "agent_status", "idle")
	_ = extras.Extras("hc:lim", rawLim)
	outLim := extras.Extras("hc:lim", rawLim)
	if outLim.Val("agent_status") != "blocked" || outLim.Val("blocked_kind") != "usage_limit" {
		t.Fatalf("expected usage_limit blocked pane, got %v", outLim)
	}
	if redecorated < 2 {
		t.Errorf("expected redecorate for disconnected + usage_limit, got %d", redecorated)
	}
}

func TestRestartAgentFallbackResumesDisconnectedBareShell(t *testing.T) {
	f := newHub()
	gets := 0
	f.calls["pane.get"] = func(*jsonx.Object) (any, *jsonx.Object) {
		gets++
		if gets == 1 {
			// Disconnected pane: back at bare PowerShell, no running agent.
			return map[string]any{"pane": map[string]any{"agent": nil, "foreground_cwd": `C:\work`}}, nil
		}
		return map[string]any{"pane": map[string]any{"agent": "codex", "agent_session": map[string]any{"agent": "codex", "value": "019d-resumed"}}}, nil
	}
	var start, prompt string
	f.calls["agent.start"] = func(p *jsonx.Object) (any, *jsonx.Object) { start = js(p); return map[string]any{}, nil }
	f.calls["agent.prompt"] = func(p *jsonx.Object) (any, *jsonx.Object) { prompt = js(p); return map[string]any{}, nil }
	reg, _ := hubReg(f)
	got := routetest.Obj(t, reg, "POST", "/api/herdr/restart-agent",
		`{"pane_id":"hc:p1","agent":"codex","session_id":"019d-old","then_prompt":"continue task"}`, 200)
	wantJSON(t, got, `{"result":{"session_id":"019d-resumed"}}`)
	if start != `{"name":"codex-1a2b3c4d","kind":"codex","pane_id":"hc:p1","args":["resume","019d-old"],"timeout_ms":60000}` {
		t.Fatalf("start = %s", start)
	}
	if prompt != `{"target":"codex-1a2b3c4d","text":"continue task"}` {
		t.Fatalf("prompt = %s", prompt)
	}
}
