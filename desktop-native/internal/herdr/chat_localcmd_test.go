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
