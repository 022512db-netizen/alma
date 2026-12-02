//go:build e2e

package app

// The subagent dialog: what it was sent to do as the title, the prompt as a
// quiet block (its parentheses never read as TeX), its steps folded into
// lines as in the chat.

import (
	"fmt"
	"testing"
	"time"
)

func testE2EHdcSubagentDialog(t *testing.T, dark bool) {
	scheme := "light"
	if dark {
		scheme = "dark"
	}
	prompt := "Read /Users/me/.cache/port-brief.md and follow it. WT = /Users/me/.cache/wt/port-workspaces (branch `port-workspaces`). Your groups: workspaces (76 routes — CRUD, file-tree/ops, git operations, worktrees, preview server, pinned reference) and refs (33). Git operations: shell out to the git binary exactly as Node does (same args, env, error mapping) rather than a Go git library, so behavior matches. Routes depending on the GitHub CLI (`gh`), LLM calls (consult, translate) may stay proxied — list them."
	items := []any{map[string]any{"id": "su", "kind": "user", "text": prompt, "time": "2026-11-02T10:00:14Z"}}
	for i := range 14 {
		items = append(items, map[string]any{"id": fmt.Sprintf("st%d", i), "kind": "tool", "time": "2026-11-02T10:00:15Z",
			"tool": map[string]any{"id": fmt.Sprintf("st%d", i), "name": []string{"Bash", "Read", "Grep"}[i%3], "summary": fmt.Sprintf("Step %d", i), "input": map[string]any{"command": "ls"}, "done": true}})
	}
	items = append(items, map[string]any{"id": "sa", "kind": "assistant", "text": "The workspace routes are ported; refs next.", "time": "2026-11-02T10:01:00Z"})
	for i := 14; i < 20; i++ {
		items = append(items, map[string]any{"id": fmt.Sprintf("st%d", i), "kind": "tool", "time": "2026-11-02T10:01:15Z",
			"tool": map[string]any{"id": fmt.Sprintf("st%d", i), "name": "Bash", "summary": fmt.Sprintf("Step %d", i), "input": map[string]any{"command": "ls"}, "done": i < 19}})
	}
	hdcFakeSubagent = map[string]any{"page": map[string]any{"items": items, "start": 0, "end": len(items)}, "agent": map[string]any{"type": "general-purpose", "finished": false}}
	t.Cleanup(func() { hdcFakeSubagent = nil })

	e := hdcE2ESetup(t, dark)
	tt := e.tt
	e.until(t, "working transcript", func() bool { return tt.HasText("Keep the ledger merge-only") })
	// The subagents' segment of the status bar, named by its noun.
	pill := e.find(t, hdcPlural("herdr.subagent.noun", "subagent", "subagents", 2))
	tt.ClickAt(pill.X+pill.W/2, pill.Y+pill.H/2)
	e.idle(900 * time.Millisecond)
	shot(t, tt, "subdlg-pill-"+scheme)
	r := e.find(t, "Run the ledger tests")
	tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
	e.idle(2 * time.Second)
	shot(t, tt, "subdlg-open-"+scheme)
	e.until(t, "subagent steps", func() bool { return tt.HasText("The workspace routes are ported; refs next.") })
	shot(t, tt, "subdlg-"+scheme)
	if !tt.HasText("general-purpose · Working · 20 tool calls") {
		t.Errorf("no meta line; texts: %v", tt.Texts())
	}
	// The prompt opens to its full length.
	r = e.find(t, prompt)
	tt.ClickAt(r.X+20, r.Y+r.H/2)
	e.idle(600 * time.Millisecond)
	shot(t, tt, "subdlg-prompt-"+scheme)
}

func TestE2EHdcSubagentDialog(t *testing.T)     { testE2EHdcSubagentDialog(t, false) }
func TestE2EHdcSubagentDialogDark(t *testing.T) { testE2EHdcSubagentDialog(t, true) }
