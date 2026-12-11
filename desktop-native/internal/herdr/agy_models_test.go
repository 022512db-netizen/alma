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
