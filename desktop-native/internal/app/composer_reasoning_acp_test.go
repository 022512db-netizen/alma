package app

import (
	"slices"
	"testing"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// An ACP model offers the Reasoning picker only once its agent advertised a
// thinking-depth option, and then with the agent's levels.
func TestCmpSupportsReasoningACP(t *testing.T) {
	a := &App{}
	acp := &api.CmpModel{ProviderType: "acp", ID: "opus", Capabilities: api.CmpCaps{Reasoning: true, ReasoningLevels: []string{"low", "medium", "high"}}}
	if a.cmpSupportsReasoning(acp) {
		t.Fatal("acp model without agent levels shows the picker")
	}
	acp.Capabilities.AcpEffortLevels = []string{"default", "low", "medium", "high", "xhigh", "max"}
	acp.Capabilities.ReasoningLevels = []string{"low", "medium", "high", "xhigh", "max"}
	if !a.cmpSupportsReasoning(acp) {
		t.Fatal("acp model with agent levels hides the picker")
	}
	if got := cmpAllowedEfforts(acp); !slices.Equal(got, []string{"low", "medium", "high", "xhigh", "max"}) {
		t.Fatalf("levels %v", got)
	}
	if !a.cmpSupportsReasoning(&api.CmpModel{ProviderType: "openai", Capabilities: api.CmpCaps{Reasoning: true}}) {
		t.Fatal("other providers unchanged")
	}
}

// A capability-only change (same list) still refetches the composer's models.
func TestCmpModelsSigFollowsTheLoadGeneration(t *testing.T) {
	a := &App{models: []api.Model{{ProviderID: "p", ID: "m"}}}
	before := a.cmpModelsSig()
	a.modelsGen++
	if a.cmpModelsSig() == before {
		t.Fatal("same sig after a models reload")
	}
}

// Fast shows for an ACP model once its agent advertised a Fast switch
// (codex-acp's "fast-mode"), as it does for a plugin's priority tier.
func TestCmpSupportsFastACP(t *testing.T) {
	a := &App{}
	codex := &api.CmpModel{ProviderType: "acp", ID: "gpt-5.5"}
	if a.cmpSupportsFast(codex) {
		t.Fatal("acp model without a Fast switch shows Fast")
	}
	codex.Capabilities.AcpFastMode = true
	if !a.cmpSupportsFast(codex) {
		t.Fatal("acp model with a Fast switch hides Fast")
	}
	if a.cmpSupportsFast(&api.CmpModel{ProviderType: "openai", Capabilities: api.CmpCaps{AcpFastMode: true}}) {
		t.Fatal("acpFastMode counts outside ACP")
	}
	if !a.cmpSupportsFast(&api.CmpModel{ProviderType: "plugin", Capabilities: api.CmpCaps{ServiceTiers: []string{"priority"}}}) {
		t.Fatal("priority tier unchanged")
	}
}
