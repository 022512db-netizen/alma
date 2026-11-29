package herdr

import "testing"

// Claude Code records /new and /reset, its names for /clear, as /clear in
// the new session: the chat must not stand in for them, or a "/new · Shown
// on the terminal" stayed below everything said after it.
func TestClaudeLocalCommandClearAliases(t *testing.T) {
	p := ChatPane{Agent: "claude"}
	for _, msg := range []string{"/new", "/reset", " /New ", "/clear", "/compact keep the plan"} {
		if got := p.ClaudeLocalCommand(msg); got != "" {
			t.Errorf("ClaudeLocalCommand(%q) = %q, want none", msg, got)
		}
	}
	if got := p.ClaudeLocalCommand("/status"); got != "status" {
		t.Errorf("ClaudeLocalCommand(/status) = %q, want status", got)
	}
}

// A codex pane herdr names no process for (Windows) still shows "/status"
// on its screen: its session says codex (Discord: sukkk, 2026-11-29).
func TestCommandShowsOnScreenBySession(t *testing.T) {
	p := ChatPane{SessionAgent: "codex", SessionKind: "id"}
	if !p.CommandShowsOnScreen("/status") {
		t.Fatal("codex session: /status should show on the screen")
	}
	if p.CommandShowsOnScreen("hello /status") {
		t.Fatal("a message is not a command")
	}
	if (ChatPane{SessionAgent: "claude"}).CommandShowsOnScreen("/status") {
		t.Fatal("claude records its commands")
	}
	if (ChatPane{SessionAgent: "claude"}).ClaudeLocalCommand("/cost") != "cost" {
		t.Fatal("claude session: /cost is a local command")
	}
}
