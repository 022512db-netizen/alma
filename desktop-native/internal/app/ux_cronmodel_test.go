package app

import (
	"testing"
	"time"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// A scheduled task can name its own model; Automatic leaves it to the
// chat's model, else the default one, and an edit back to Automatic
// clears a model the task had (Discord: humorce).
func TestCronTaskModel(t *testing.T) {
	now := time.Date(2026, 12, 9, 8, 0, 0, 0, time.Local)
	f := cronNewForm(now)
	f.prompt = "Summarize my inbox"
	b, ok := f.body(now)
	if !ok {
		t.Fatal("body not ok")
	}
	if _, has := b["payload"].(map[string]any)["model"]; has {
		t.Fatalf("Automatic sent a model: %v", b["payload"])
	}
	f.model = "openai:gpt-5"
	b, _ = f.body(now)
	if m := b["payload"].(map[string]any)["model"]; m != "openai:gpt-5" {
		t.Fatalf("model %v, want openai:gpt-5", m)
	}

	j := api.CronJob{Name: "x", ScheduleType: "every", Schedule: "30m", ExecutionMode: "isolated",
		Payload: api.CronJobPayload{AgentTurn: "hi", Model: "anthropic:claude"}}
	g := cronFormFor(j, now)
	if g.model != "anthropic:claude" {
		t.Fatalf("form model %q", g.model)
	}
	g.model = ""
	pt, _ := g.patch(now)
	if m, has := pt["payload"].(map[string]any)["model"]; !has || m != "" {
		t.Fatalf("Automatic patch payload %v, want model cleared", pt["payload"])
	}

	a := &App{models: []api.Model{{ProviderID: "openai", ProviderName: "OpenAI", ID: "gpt-5", Name: "GPT-5"}}}
	opts := a.cronModelOpts("gone:model")
	if len(opts) != 3 || opts[0].value != "" || opts[1].value != "openai:gpt-5" || opts[1].label != "GPT-5 · OpenAI" || opts[2].value != "gone:model" {
		t.Fatalf("opts %+v", opts)
	}
}
