//go:build e2e

package app

import (
	"strings"
	"testing"
	"time"
)

// subPanelRow is left padded out to Claude Code's main column, then the
// /diff panel's text, which newer versions draw by its background alone.
func subPanelRow(left, panel string) string {
	if panel == "" {
		return left
	}
	return left + strings.Repeat(" ", max(1, 88-len([]rune(left)))) + panel
}

// A subagent asks for a command beside a /diff panel with no edge (hq,
// 2026-11-23): the card read the panel's rows into its title, command and
// notes. It now reads the panel off, and the command whole from the call
// waiting in the subagent's transcript.
func TestE2EHdcSubagentPrompt(t *testing.T) {
	whole := `cd ~/dev/wt/magpie-acct-weight && F=($(cat ../magpie-acct-weight-scratch/files.txt)); timeout 3000 mac-run node --test --test-concurrency=3 $F`
	screen := strings.Join([]string{
		subPanelRow("✻ Waiting for 2 background agents to finish", "2 tests/generated (show)"),
		subPanelRow("", "38517.port (untracked)"),
		subPanelRow("", "agy_s.txt"),
		subPanelRow("", "autogroup-kinds/"),
		subPanelRow("", "devin/config.json"),
		subPanelRow(strings.Repeat("─", 86), strings.Repeat("─", 40)),
		subPanelRow(" Bash command · from the general-purpose agent", "New file not yet staged."),
		subPanelRow(" Run shell command", "Run `git add :/38517.port` to see line counts."),
		subPanelRow(strings.Repeat("╌", 86), strings.Repeat("─", 40)),
		subPanelRow(" │ cd ~/dev/wt/magpie-acct-weight && F=($(cat", "agy_s.txt (untracked)"),
		subPanelRow(" │ ../magpie-acct-weight-scratch/files.txt)); timeout 3000", "New file not yet staged."),
		subPanelRow(strings.Repeat("╌", 86), strings.Repeat("─", 40)),
		subPanelRow(" │ Dangerous rm operation not ruled out", "Run `git add :/autogroup-kinds/` to see line counts."),
		"",
		" Do you want to proceed?",
		" ❯ 1. Yes",
		"   2. No",
		"",
		" Esc to cancel · Tab to amend",
	}, "\n")
	hdcE2EFixture = func(fx *hdcFixture) {
		fx.Screens["p3"] = screen
		fx.Chats["p3"] = fx.Chats["p1"] // two subagents at work
	}
	hdcFakeSubagent = map[string]any{
		"agent": map[string]any{"type": "general-purpose"},
		"page": map[string]any{"start": 0, "end": 1, "items": []any{
			map[string]any{"id": "s1", "kind": "tool", "time": "2026-11-02T10:00:20Z", "tool": map[string]any{
				"id": "s1", "name": "Bash", "summary": "cd ~/dev/wt/magpie-acct-weight", "input": map[string]any{"command": whole}, "done": false}},
		}},
	}
	t.Cleanup(func() { hdcE2EFixture, hdcFakeSubagent = nil, nil })
	e, _, _ := hdc2E2ESetup(t, true)
	tt := e.tt
	e.cur = "p3"
	tt.Frame()
	e.until(t, "prompt banner", func() bool { return tt.HasText("Do you want to proceed?") })
	e.until(t, "the subagent's command", func() bool {
		for _, s := range tt.Texts() {
			if strings.Contains(s, "mac-run node --test") {
				return true
			}
		}
		return false
	})
	tt.Move(640, 5)
	e.idle(900 * time.Millisecond)
	shot(t, tt, "subprompt-dark")
	for _, s := range tt.Texts() {
		if strings.Contains(s, "New file not yet staged") || strings.Contains(s, "(untracked)") && strings.Contains(s, "cd ~/") {
			t.Fatalf("the panel's rows are in the card: %q", s)
		}
	}
	if !tt.HasText("Bash command · from the general-purpose agent") {
		t.Fatalf("title; texts: %q", tt.Texts())
	}
}
