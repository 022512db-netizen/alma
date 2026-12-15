package herdr

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
)

func TestPermissionModeDetectionAndApply(t *testing.T) {
	if got := PermissionModeFromArgv("claude", []string{"/Users/u/.local/share/claude/versions/2.1.316", "--model", "opus"}); got != PermissionModeAsk {
		t.Fatalf("claude default: got %q, want ask", got)
	}
	if got := PermissionModeFromArgv("claude", []string{"claude", "--dangerously-skip-permissions", "--resume", "s1"}); got != PermissionModeBypass {
		t.Fatalf("claude skip: got %q, want bypass", got)
	}
	if got := PermissionModeFromArgv("claude", []string{"claude", "--permission-mode", "bypassPermissions"}); got != PermissionModeBypass {
		t.Fatalf("claude permission-mode bypass: got %q, want bypass", got)
	}
	if got := PermissionModeFromArgv("claude", []string{"claude", "--permission-mode=dontAsk"}); got != PermissionModeBypass {
		t.Fatalf("claude permission-mode=dontAsk: got %q, want bypass", got)
	}
	if got := PermissionModeFromArgv("claude", []string{"claude", "--permission-mode", "plan"}); got != PermissionModeAsk {
		t.Fatalf("claude plan: got %q, want ask", got)
	}
	if got := PermissionModeFromArgv("codex", []string{"codex", "-m", "gpt-5"}); got != PermissionModeAsk {
		t.Fatalf("codex default: got %q, want ask", got)
	}
	if got := PermissionModeFromArgv("codex", []string{"codex", "--dangerously-bypass-approvals-and-sandbox"}); got != PermissionModeBypass {
		t.Fatalf("codex bypass: got %q, want bypass", got)
	}
	if got := PermissionModeFromArgv("codex", []string{"codex", "--yolo"}); got != PermissionModeBypass {
		t.Fatalf("codex yolo: got %q, want bypass", got)
	}
	if got := PermissionModeFromArgv("codex", []string{"codex", "-a", "never"}); got != PermissionModeBypass {
		t.Fatalf("codex -a never: got %q, want bypass", got)
	}
	if got := PermissionModeFromArgv("pi", []string{"pi", "--model", "opus"}); got != "" {
		t.Fatalf("pi unsupported: got %q, want empty", got)
	}

	// ApplyPermissionMode transitions preserving unrelated flags.
	if got := ApplyPermissionMode("claude", []string{"--model", "opus"}, PermissionModeBypass); !slices.Equal(got, []string{"--dangerously-skip-permissions", "--model", "opus"}) {
		t.Fatalf("claude -> bypass: %v", got)
	}
	if got := ApplyPermissionMode("claude", []string{"--dangerously-skip-permissions", "--model", "opus", "--permission-mode", "bypassPermissions"}, PermissionModeAsk); !slices.Equal(got, []string{"--model", "opus"}) {
		t.Fatalf("claude -> ask: %v", got)
	}
	if got := ApplyPermissionMode("codex", []string{"-m", "gpt-5", "--full-auto", "-a", "on-request", "-s", "workspace-write"}, PermissionModeBypass); !slices.Equal(got, []string{"--dangerously-bypass-approvals-and-sandbox", "-m", "gpt-5"}) {
		t.Fatalf("codex -> bypass: %v", got)
	}
	if got := ApplyPermissionMode("codex", []string{"--dangerously-bypass-approvals-and-sandbox", "--yolo", "-a", "never", "-m", "gpt-5"}, PermissionModeAsk); !slices.Equal(got, []string{"-m", "gpt-5"}) {
		t.Fatalf("codex -> ask: %v", got)
	}
}

func TestSleepSetPermissionModeAndRoute(t *testing.T) {
	dir := t.TempDir()
	sl := NewHerdrSleep(filepath.Join(dir, "sleeping.json"), nil)
	p := obj(
		"pane_id", "hc:t1",
		"tab_id", "hc:tab1",
		"workspace_id", "hc:ws1",
		"agent", "claude",
		"agent_session", obj("agent", "claude", "kind", "id", "value", "sess-1"),
		"args", strs([]string{"--model", "opus"}),
		"cwd", "/tmp",
		"terminal_title", "Fix",
		"slept_at", float64(1000),
		"asleep", true,
	)
	sl.Add(p)
	if got := sl.PermissionMode("hc:t1"); got != PermissionModeAsk {
		t.Fatalf("sleeping initial mode: got %q, want ask", got)
	}

	s := &Service{
		Hub: func(context.Context, string, *jsonx.Object) (*jsonx.Object, bool, error) {
			return obj(), true, nil
		},
		Runtime: &Runtime{Sleep: sl},
	}
	reg := router.New("")
	s.Register(reg)

	req := httptest.NewRequest(http.MethodPost, "/api/herdr/permission-mode", strings.NewReader(`{"pane_id":"hc:t1","mode":"bypass"}`))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	if err := s.permissionModeRoute(w, req, []byte(`{"pane_id":"hc:t1","mode":"bypass"}`), false); err != nil {
		t.Fatal(err)
	}
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"permission_mode":"bypass"`) || !strings.Contains(w.Body.String(), `"sleeping":true`) {
		t.Fatalf("unexpected route response: %d %s", w.Code, w.Body.String())
	}
	if got := sl.PermissionMode("hc:t1"); got != PermissionModeBypass {
		t.Fatalf("sleeping updated mode: got %q, want bypass", got)
	}

	// Switch back to ask.
	updated, err := sl.SetPermissionMode("hc:t1", PermissionModeAsk)
	if err != nil || !updated {
		t.Fatalf("set back to ask: updated=%v err=%v", updated, err)
	}
	if got := sl.PermissionMode("hc:t1"); got != PermissionModeAsk {
		t.Fatalf("sleeping back to ask: got %q, want ask", got)
	}
	if got := strsOf(sl.Get("hc:t1").Val("args")); !slices.Equal(got, []string{"--model", "opus"}) {
		t.Fatalf("sleeping args after ask: %v", got)
	}
}

func TestPermissionModeRouteLiveRestartAndFreshPane(t *testing.T) {
	f := newHub()
	gets, procs := 0, 0
	f.calls["pane.get"] = func(*jsonx.Object) (any, *jsonx.Object) {
		gets++
		switch gets {
		case 1:
			return map[string]any{"pane": map[string]any{"pane_id": "hc:t2", "agent": "codex", "foreground_cwd": "/tmp"}}, nil
		case 2:
			return map[string]any{"pane": map[string]any{"pane_id": "hc:t2", "agent": nil, "foreground_cwd": "/tmp"}}, nil
		}
		return map[string]any{"pane": map[string]any{"pane_id": "hc:t2", "agent": "codex", "foreground_cwd": "/tmp"}}, nil
	}
	f.calls["pane.process_info"] = func(*jsonx.Object) (any, *jsonx.Object) {
		procs++
		if procs == 1 {
			return map[string]any{"process_info": map[string]any{
				"shell_pid":                   10.0,
				"foreground_process_group_id": 20.0,
				"foreground_processes": []any{
					map[string]any{"pid": 20.0, "argv": []any{"codex", "-m", "gpt-5"}, "cwd": "/tmp"},
				},
			}}, nil
		}
		return map[string]any{"process_info": map[string]any{
			"shell_pid":                   10.0,
			"foreground_process_group_id": 10.0,
			"foreground_processes":        []any{},
		}}, nil
	}
	f.calls["pane.send_keys"] = func(*jsonx.Object) (any, *jsonx.Object) { return nil, nil }
	f.calls["pane.send_text"] = func(*jsonx.Object) (any, *jsonx.Object) { return nil, nil }
	var startedArgs []string
	f.calls["agent.start"] = func(p *jsonx.Object) (any, *jsonx.Object) {
		startedArgs = strsOf(p.Val("args"))
		return map[string]any{}, nil
	}
	reg, _ := hubReg(f)
	got := routetest.Obj(t, reg, "POST", "/api/herdr/permission-mode", `{"pane_id":"hc:t2","mode":"bypass"}`, 200)
	if mode, _ := val(objOf(got.Val("result")), "permission_mode").(string); mode != "bypass" {
		t.Fatalf("unexpected response: %s", js(got))
	}
	if !slices.Equal(startedArgs, []string{"--dangerously-bypass-approvals-and-sandbox", "-m", "gpt-5"}) {
		t.Fatalf("unexpected start args: %v", startedArgs)
	}
}
