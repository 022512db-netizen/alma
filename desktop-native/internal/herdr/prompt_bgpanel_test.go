package herdr

import (
	"reflect"
	"strings"
	"testing"
)

// bgPanelRow is left padded out to Claude Code's main column, then the
// /diff panel's text: newer versions draw that panel by its background
// alone, with no edge to cut at.
func bgPanelRow(left, panel string) string {
	if panel == "" {
		return left
	}
	n := 0
	for _, g := range promptGraphemes(left) {
		n += promptCellWidth(g)
	}
	return left + strings.Repeat(" ", max(1, 88-n)) + panel
}

// The permission a subagent asked for, beside a /diff panel with no edge
// (hq, 2026-11-23): the panel's rows ran into the title, the command and
// the notes, and the card read "──── New file not yet staged." over a
// command with file names in it.
var bgPanelScreen = strings.Join([]string{
	bgPanelRow("  - TRAE CN：GUI 全套还在 mac1 上跑。", ""),
	bgPanelRow("  - Wing8Aqua 账号轮换：agent 在查。", "38517.port"),
	bgPanelRow("  - Passings_z 的 MCP 提示：agent 在改。", "agy_s.txt"),
	bgPanelRow("", "autogroup-kinds/"),
	bgPanelRow(`⏺ Agent "Pi magpie.ts classifier input (#7521)" is waiting on its own background work · bun`, "devin/config.json"),
	bgPanelRow("37m 14s", "ds-toolpair/"),
	bgPanelRow("⏺ #7521 的修复已经写好，提交是 fafd3d832，还没推送。agent", "dsh-uninstall-base/"),
	bgPanelRow("  正在这个提交上把测试重跑一遍，跑过了才推送、发版。", "heal.txt"),
	bgPanelRow("", "↓ 40 more below (opt+↓ to scroll)"),
	bgPanelRow("✻ Waiting for 2 background agents to finish", "2 tests/generated (show)"),
	"",
	bgPanelRow(`⏺ Agent "Say why MCP hub drops servers" is waiting on its own background work · 13m 25s`, strings.Repeat("─", 69)),
	bgPanelRow("", "38517.port (untracked)"),
	bgPanelRow(strings.Repeat("─", 86), strings.Repeat("─", 69)),
	bgPanelRow(" Bash command · from the general-purpose agent", "New file not yet staged."),
	bgPanelRow(" Run shell command", "Run `git add :/38517.port` to see line counts."),
	bgPanelRow(strings.Repeat("╌", 86), strings.Repeat("─", 69)),
	bgPanelRow(" │ cd ~/dev/wt/magpie-acct-weight && F=($(cat", "agy_s.txt (untracked)"),
	bgPanelRow(` │ ../magpie-acct-weight-scratch/files.txt) $(grep -l 'accountWeights\|routing:`, strings.Repeat("─", 69)),
	bgPanelRow(` │ "weight"' internal/gui/tests/*.test.cjs)); F=(${(u)F}); echo ${#F}; timeout 3000`, "New file not yet staged."),
	bgPanelRow(strings.Repeat("╌", 86), strings.Repeat("─", 69)),
	bgPanelRow(" │ Dangerous rm operation not ruled out — the shell may read this command differently", "New file not yet staged."),
	bgPanelRow(" │ than it was parsed", "Run `git add :/autogroup-kinds/` to see line counts."),
	"",
	" Do you want to proceed?",
	" ❯ 1. Yes",
	"   2. No",
	"",
	" Esc to cancel · Tab to amend",
}, "\n")

func TestPromptBesideAPanelWithNoEdge(t *testing.T) {
	p := ParsePrompt(bgPanelScreen)
	if p == nil || p.Question == nil || *p.Question != "Do you want to proceed?" {
		t.Fatalf("question: %+v", p)
	}
	if len(p.Options) != 2 || p.Options[0].Label != "Yes" || p.Options[1].Label != "No" {
		t.Fatalf("options: %+v", p.Options)
	}
	c := p.Context
	if c == nil || c.Title != "Bash command · from the general-purpose agent" || !reflect.DeepEqual(c.Detail, []string{"Run shell command"}) {
		t.Fatalf("context: %+v", c)
	}
	if c.Command == nil || *c.Command != `cd ~/dev/wt/magpie-acct-weight && F=($(cat ../magpie-acct-weight-scratch/files.txt) $(grep -l 'accountWeights\|routing: "weight"' internal/gui/tests/*.test.cjs)); F=(${(u)F}); echo ${#F}; timeout 3000` {
		t.Fatalf("command: %q", *c.Command)
	}
	if !reflect.DeepEqual(c.Notes, []string{"Dangerous rm operation not ruled out — the shell may read this command differently than it was parsed"}) {
		t.Fatalf("notes: %q", c.Notes)
	}
}

// The command the screen cut short comes whole from the call waiting on it
// in the subagent's transcript.
func TestAlignPromptTakesASubagentsCommand(t *testing.T) {
	whole := `cd ~/dev/wt/magpie-acct-weight && F=($(cat ../magpie-acct-weight-scratch/files.txt) $(grep -l 'accountWeights\|routing: "weight"' internal/gui/tests/*.test.cjs)); F=(${(u)F}); echo ${#F}; timeout 3000 mac-run node --test $F`
	p := AlignPrompt(ParsePrompt(bgPanelScreen), []ToolCall{{ID: "a", Name: "Agent"}, {ID: "b", Name: "Bash", Input: map[string]any{"command": whole}}})
	if p.Context == nil || p.Context.Command == nil || *p.Context.Command != whole || !p.Context.FromCall {
		t.Fatalf("context: %+v", p.Context)
	}
	if p.Context.Title != "Bash command · from the general-purpose agent" {
		t.Fatalf("title: %q", p.Context.Title)
	}
}

// Prose that happens to line up isn't a panel.
func TestNoPanelInProse(t *testing.T) {
	var rows []string
	for i := 0; i < 12; i++ {
		rows = append(rows, strings.Repeat("word ", 10+i%5)+"end of a line that wraps somewhere")
	}
	if c, ok := PanelColumn(rows); ok {
		t.Fatalf("panel at %d in prose", c)
	}
}
