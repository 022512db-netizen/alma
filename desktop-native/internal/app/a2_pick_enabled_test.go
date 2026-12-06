package app

import (
	"testing"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// The tool picker offers the chat picker's enabled models when a provider's
// own list is empty, never an ACP agent's (Discord: Moon).
func TestA2PickOffersEnabledModels(t *testing.T) {
	a := New()
	st := a.a2PickSt()
	st.asked, st.loaded, st.ready = true, true, true
	st.models = []api.Model{{ProviderID: "o", ProviderType: "openai", ID: "gpt-4o-mini"}}
	a.models = []api.Model{
		{ProviderID: "o", ProviderType: "openai", ID: "gpt-4o-mini"},
		{ProviderID: "local", ProviderType: "custom", ID: "qwen3"},
		{ProviderID: "cc", ProviderType: "acp", ID: "claude-code"},
	}
	got := map[string]bool{}
	for _, m := range a.a2PickModels(false) {
		if got[m.Key()] {
			t.Fatalf("%s listed twice", m.Key())
		}
		got[m.Key()] = true
	}
	if !got["o:gpt-4o-mini"] || !got["local:qwen3"] || got["cc:claude-code"] || len(got) != 2 {
		t.Fatalf("listed %v", got)
	}
}
