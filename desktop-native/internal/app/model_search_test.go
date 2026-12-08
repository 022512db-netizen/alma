package app

import "testing"

func TestModelMatch(t *testing.T) {
	for _, c := range []struct {
		q      string
		fields []string
		want   bool
	}{
		{"opus55", []string{"claude-opus-5-5"}, true},
		{"opus 5.5", []string{"claude-opus-5-5"}, true},
		{"opus", []string{"claude-opus-5-5"}, true},
		{"gpt4o", []string{"gpt-4o-mini", "GPT-4o mini"}, true},
		{"orchestrator", []string{"agy-orch-1", "Orchestrator"}, true},
		{"sonnet55", []string{"claude-opus-5-5", "Claude Opus 5.5"}, false},
		{"", []string{"x"}, true},
		{"--", []string{"a--b"}, true},
		{"--", []string{"ab"}, false},
	} {
		if got := modelMatch(c.q, c.fields...); got != c.want {
			t.Errorf("modelMatch(%q, %q) = %v, want %v", c.q, c.fields, got, c.want)
		}
	}
}
