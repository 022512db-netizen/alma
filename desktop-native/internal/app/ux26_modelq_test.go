package app

import (
	"testing"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// The model search ignores separators, wants every word, and leads with
// the best match even when another provider is selected.
func TestUx26ModelSearch(t *testing.T) {
	a := New()
	a.cmp.models = []api.CmpModel{
		{ProviderID: "or", ProviderName: "OpenRouter", ID: "openai/gpt-5-mini", Name: "GPT-5 Mini"},
		{ProviderID: "an", ProviderName: "Anthropic", ID: "claude-sonnet-4-5", Name: "Claude Sonnet 4.5"},
		{ProviderID: "an", ProviderName: "Anthropic", ID: "claude-opus-4-1", Name: "Claude Opus 4.1"},
		{ProviderID: "oa", ProviderName: "OpenAI", ID: "gpt-5", Name: "GPT-5"},
	}
	first := func(q string) string {
		a.cmp.modelQ = q
		for _, it := range a.cmpModelItems("an:claude-sonnet-4-5") {
			if it.m != nil {
				return it.m.ID
			}
		}
		return ""
	}
	for q, want := range map[string]string{
		"gpt5":       "gpt-5",
		"sonnet45":   "claude-sonnet-4-5",
		"opus 4":     "claude-opus-4-1",
		"gpt 5 mini": "openai/gpt-5-mini",
		"nothing":    "",
	} {
		if got := first(q); got != want {
			t.Errorf("%q leads with %q, want %q", q, got, want)
		}
	}
	if got := first(""); got != "claude-sonnet-4-5" {
		t.Errorf("with no search the selection leads, got %q", got)
	}
}
