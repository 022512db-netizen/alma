package acpsession

import "testing"

func TestNormalizeModelID(t *testing.T) {
	for _, c := range []struct{ cmd, in, want string }{
		{"claude-code-acp", "Default (recommended)", "default"},
		{"claude-code-acp", "Opus", "opus"},
		{"claude-code-acp", "sonnet", "sonnet"},
		{"claude-code-acp", "gpt-5(high)", "gpt-5"},
		{"claude-code-acp", "", ""},
		{"agy-acp", "Gemini 3 Pro", "Gemini 3 Pro"},
		{"agy", "Gemini 3.1 Pro (High)", "Gemini 3.1 Pro (High)"},
		{"/usr/local/bin/agy.exe", "Claude Sonnet 4.6", "Claude Sonnet 4.6"},
	} {
		if got := NormalizeModelID(c.cmd, c.in); got != c.want {
			t.Errorf("NormalizeModelID(%q,%q)=%q want %q", c.cmd, c.in, got, c.want)
		}
	}
}
