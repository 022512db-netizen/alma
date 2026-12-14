package herdr

import (
	"slices"
	"testing"
)

// A running agy chat's picker lists each model once, at the level the
// chat is on, and checks the one the transcript or agy's log names.
func TestAgyRunningModels(t *testing.T) {
	l := AgentLaunch{Efforts: AgyEfforts, Models: []AgentModelOption{
		{ID: "gemini-4-neon-xhigh", Label: "Gemini 4 Neon (XHigh)"},
		{ID: "gemini-4-neon-high", Label: "Gemini 4 Neon (High)"},
		{ID: "gemini-4-neon-low", Label: "Gemini 4 Neon (Low)"},
		{ID: "gemini-4-carbon-medium", Label: "Gemini 4 Carbon (Medium)"},
		{ID: "gemini-4-carbon-high", Label: "Gemini 4 Carbon (High)"},
		{ID: "orchestrator", Label: "Orchestrator (Neon/Carbon/Argon)"},
		{ID: "claude-opus-5-5-low"},
	}}
	out, checked, levels := AgyRunningModels(l, "Gemini 4 Neon", "low")
	var names, ids []string
	for _, m := range out.Models {
		names, ids = append(names, m.Name()), append(ids, m.ID)
	}
	if !slices.Equal(names, []string{"Gemini 4 Neon", "Gemini 4 Carbon", "Orchestrator (Neon/Carbon/Argon)", "claude-opus-5-5"}) {
		t.Errorf("names %q", names)
	}
	// At the chat's level where the model takes it, else High, else its only one.
	if !slices.Equal(ids, []string{"gemini-4-neon-low", "gemini-4-carbon-high", "orchestrator", "claude-opus-5-5-low"}) {
		t.Errorf("ids %q", ids)
	}
	if checked != "gemini-4-neon-low" || !slices.Equal(levels, []string{"low", "high", "xhigh"}) {
		t.Errorf("checked %q levels %q", checked, levels)
	}
	if out.ModelName(checked) != "Gemini 4 Neon" {
		t.Errorf("chip %q", out.ModelName(checked))
	}
	// The transcript's id form, and a model with no levels.
	if _, checked, levels := AgyRunningModels(l, "gemini-4-carbon", "medium"); checked != "gemini-4-carbon-medium" || !slices.Equal(levels, []string{"medium", "high"}) {
		t.Errorf("id form: %q %q", checked, levels)
	}
	if _, checked, levels := AgyRunningModels(l, "Orchestrator (Neon/Carbon/Argon)", ""); checked != "orchestrator" || len(levels) != 0 {
		t.Errorf("no levels: %q %q", checked, levels)
	}
	if _, checked, _ := AgyRunningModels(l, "Gemini 9", "high"); checked != "" {
		t.Errorf("unlisted checked %q", checked)
	}
}

func TestAgyLaunchModels(t *testing.T) {
	raw := AgentLaunch{
		Efforts:       AgyEfforts,
		ModelArgs:     []string{"--model", "{model}"},
		EffortArgs:    []string{"--effort", "{effort}"},
		CurrentModel:  "gemini-4-neon-xhigh",
		CurrentEffort: "xhigh",
		Models: []AgentModelOption{
			{ID: "gemini-4-neon-high", Label: "Gemini 4 Neon (High)"},
			{ID: "gemini-4-neon-xhigh", Label: "Gemini 4 Neon (XHigh)"},
			{ID: "gemini-4-neon-low", Label: "Gemini 4 Neon (Low)"},
			{ID: "gemini-pro-orchestrator-neon", Label: "Orchestrator (Neon)"},
			{ID: "claude-opus-5-5-low", Label: "Claude Opus 5.5 (Low)"},
			{ID: "claude-opus-5-5-medium", Label: "Claude Opus 5.5 (Medium)"},
			{ID: "claude-opus-5-5-high", Label: "Claude Opus 5.5 (High)"},
		},
	}
	l := AgyLaunchModels(raw)
	if l.CurrentModel != "gemini-4-neon" || l.CurrentEffort != "xhigh" {
		t.Fatalf("current: %q %q", l.CurrentModel, l.CurrentEffort)
	}
	if got := l.ModelName(l.StartModel("")); got != "Gemini 4 Neon" {
		t.Errorf("modelName: %q", got)
	}
	if got := l.StartEffort("", ""); got != "xhigh" {
		t.Errorf("startEffort: %q", got)
	}
	if got := l.EffortsFor(""); !slices.Equal(got, []string{"low", "high", "xhigh"}) {
		t.Errorf("default efforts: %v", got)
	}
	// Picking Claude Opus 5.5 (which doesn't take xhigh) falls back to its default (medium), and emits non-conflicting base args.
	if got := l.StartEffort("claude-opus-5-5", ""); got != "medium" {
		t.Errorf("opus startEffort: %q", got)
	}
	if got := l.Args("gemini-4-neon", "low"); !slices.Equal(got, []string{"--model", "gemini-4-neon", "--effort", "low"}) {
		t.Errorf("args: %v", got)
	}
	// Non-thinking model hides efforts and drops --effort.
	if got := l.EffortsFor("gemini-pro-orchestrator-neon"); len(got) != 0 {
		t.Errorf("orchestrator efforts: %v", got)
	}
	if got := l.Args("gemini-pro-orchestrator-neon", "high"); !slices.Equal(got, []string{"--model", "gemini-pro-orchestrator-neon"}) {
		t.Errorf("orchestrator args: %v", got)
	}
	// None variant splits identically to iOS/Android, and empty-catalog loading preview preserves display model + effort.
	withNone := AgyLaunchModels(AgentLaunch{
		Efforts:      AgyEfforts,
		ModelArgs:    []string{"--model", "{model}"},
		EffortArgs:   []string{"--effort", "{effort}"},
		CurrentModel: "gemini-4-neon-none",
		Models: []AgentModelOption{
			{ID: "gemini-4-neon-none", Label: "Gemini 4 Neon (None)"},
			{ID: "gemini-4-neon-high", Label: "Gemini 4 Neon (High)"},
		},
	})
	if withNone.CurrentModel != "gemini-4-neon" || withNone.CurrentEffort != "none" || !slices.Equal(withNone.EffortsFor(""), []string{"none", "high"}) {
		t.Errorf("none variant: cur=%q/%q efforts=%v", withNone.CurrentModel, withNone.CurrentEffort, withNone.EffortsFor(""))
	}
	cold := AgyLaunchModels(AgentLaunch{
		Efforts:       AgyEfforts,
		ModelArgs:     []string{"--model", "{model}"},
		EffortArgs:    []string{"--effort", "{effort}"},
		CurrentModel:  "Gemini 4 Neon (XHigh)",
		CurrentEffort: "xhigh",
		Loading:       true,
	})
	if cold.CurrentModel != "Gemini 4 Neon" || cold.CurrentEffort != "xhigh" || cold.ModelName(cold.StartModel("")) != "Gemini 4 Neon" || cold.StartEffort("", "") != "xhigh" {
		t.Errorf("cold preview: %+v", cold)
	}
}
