package app

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/herdr"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// A new session has no transcript yet (Codex writes none until the first
// message), so no settings: the model chip still shows wherever /model
// takes a click, and stays away where it doesn't (X: @hanyitim).
func TestHdcComposerInfoBeforeFirstMessage(t *testing.T) {
	p := theme.Light()
	render := func(st *herdr.AgentSettings, onModel func()) *ui.Tester {
		tt := ui.NewTester(func(c *ui.Context) {
			ui.Row(c).Width(600).Children(func() { hdcComposerInfo(c, p, st, onModel, nil) })
		}, 700, 100)
		tt.Frame()
		return tt
	}
	clicked := 0
	onModel := func() { clicked++ }

	tt := render(nil, onModel)
	if !tt.HasText("Model") {
		t.Fatalf("no model chip before the first message: %q", tt.Texts())
	}
	if err := tt.Click("Model"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if clicked != 1 {
		t.Fatalf("the chip did not send /model: %d clicks", clicked)
	}
	if tt := render(&herdr.AgentSettings{Cwd: "/tmp"}, onModel); !tt.HasText("Model") {
		t.Fatalf("settings without a model hid the chip: %q", tt.Texts())
	}
	if tt := render(nil, nil); tt.HasText("Model") {
		t.Fatalf("a chip that can't switch anything: %q", tt.Texts())
	}
	if tt := render(&herdr.AgentSettings{Model: "gpt-5.5", Effort: "high"}, onModel); !tt.HasText("gpt-5.5") || tt.HasText("Model") {
		t.Fatalf("the transcript's model is not the label: %q", tt.Texts())
	}
	// A Claude that hasn't replied yet: the chip names what it was started
	// with (settings model "opus", effortLevel "high"), not "Model".
	started := herdr.ParseAgentSettings(map[string]any{"model": nil, "effort": nil,
		"models": map[string]any{"aliases": map[string]any{}, "configured": []any{}, "default": nil, "start": "opus", "effort": "High"}})
	if tt := render(started, onModel); !tt.HasText("Opus") || tt.HasText("Model") || !tt.HasText("high effort") {
		t.Fatalf("the start model and effort are not the label: %q", tt.Texts())
	}
	// A reply's model and /effort win over what it started with.
	started.Model, started.Effort = "claude-sonnet-5-5", "low"
	if tt := render(started, onModel); !tt.HasText("Sonnet 5.5") || !tt.HasText("low effort") || tt.HasText("high effort") {
		t.Fatalf("the transcript lost to the start settings: %q", tt.Texts())
	}
}
