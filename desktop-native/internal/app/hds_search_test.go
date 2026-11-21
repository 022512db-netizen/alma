package app

import "testing"

func TestHdsSearchMatch(t *testing.T) {
	hay := []string{"Fix the ledger merge", "Keep it merge-only", "Claude", "/Users/me/alma", "Café work"}
	for _, c := range []struct {
		q    string
		want bool
	}{
		{"", true},
		{"   ", true},
		{"ledger", true},
		{"LEDGER", true},
		{"ledger claude", true}, // every word, anywhere
		{"claude ledger", true}, // in any order
		{"ledger codex", false}, // one word missing is no match
		{"alma", true},          // the folder
		{"cafe", true},          // accents dropped
		{"café", true},
		{"merge-only", true},
		{"nothing", false},
	} {
		if got := hdsSearchMatch(c.q, hay...); got != c.want {
			t.Errorf("hdsSearchMatch(%q) = %v, want %v", c.q, got, c.want)
		}
	}
}
