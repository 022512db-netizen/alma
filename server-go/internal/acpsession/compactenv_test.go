package acpsession

import "testing"

// The Context Window a user set on a Claude Code model reaches the agent as
// CLAUDE_CODE_AUTO_COMPACT_WINDOW (Discord: xiaoyumuxi).
func TestClaudeCodeCompactEnv(t *testing.T) {
	get := func(env map[string]*string) string {
		if v := env["CLAUDE_CODE_AUTO_COMPACT_WINDOW"]; v != nil {
			return *v
		}
		return ""
	}
	if got := get(ClaudeCodeCompactEnv(nil, true, 200000)); got != "200000" {
		t.Fatalf("override 200000: %q", got)
	}
	if env := ClaudeCodeCompactEnv(nil, true, 0); env != nil {
		t.Fatalf("no override: %v, want nil kept", env)
	}
	if env := ClaudeCodeCompactEnv(nil, false, 200000); env != nil {
		t.Fatalf("another agent: %v, want nil kept", env)
	}
	own := "300000"
	if got := get(ClaudeCodeCompactEnv(map[string]*string{"CLAUDE_CODE_AUTO_COMPACT_WINDOW": &own}, true, 200000)); got != "300000" {
		t.Fatalf("the user's own variable: %q, want it kept", got)
	}
	key := "k"
	in := map[string]*string{"ANTHROPIC_API_KEY": &key}
	out := ClaudeCodeCompactEnv(in, true, 150000)
	if get(out) != "150000" || out["ANTHROPIC_API_KEY"] != &key || len(in) != 1 {
		t.Fatalf("merged %v, input %v", out, in)
	}
}
