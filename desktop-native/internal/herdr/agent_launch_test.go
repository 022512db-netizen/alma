package herdr

import (
	"encoding/json"
	"reflect"
	"testing"
)

// A new chat starts its agent on the model and level picked, with the
// arguments the host says the agent takes them by.
func TestAgentLaunch(t *testing.T) {
	var v any
	json.Unmarshal([]byte(`{"models":[
		{"id":"gpt-6.2-sol","label":"GPT-6.2-Sol","description":"Fast.","efforts":["low","high"],"defaultEffort":"low"},
		{"id":"z-ai/glm-5","group":"openrouter","efforts":[]},
		{"id":"opus[1m]","label":"Opus (1M context)"},
		{"id":"bad id"}],
		"efforts":["low","medium","high","xhigh"],
		"launch":{"model":["-m","{model}"],"effort":["-c","model_reasoning_effort={effort}"]}}`), &v)
	l := ParseAgentLaunch(v)
	if !l.CanPick() || len(l.Models) != 3 {
		t.Fatalf("%+v", l)
	}
	if m := l.Model("gpt-6.2-sol"); m == nil || m.Description != "Fast." || m.DefaultEffort != "low" || !reflect.DeepEqual(m.Efforts, []string{"low", "high"}) {
		t.Fatalf("%+v", m)
	}
	for _, c := range []struct {
		model, effort string
		want          []string
	}{
		{"", "", nil},
		{"", "xhigh", []string{"-c", "model_reasoning_effort=xhigh"}},
		{"gpt-6.2-sol", "high", []string{"-m", "gpt-6.2-sol", "-c", "model_reasoning_effort=high"}},
		{"gpt-6.2-sol", "xhigh", []string{"-m", "gpt-6.2-sol"}}, // not one of its levels
		{"z-ai/glm-5", "high", []string{"-m", "z-ai/glm-5"}},    // doesn't think
		{"custom-model", "medium", []string{"-m", "custom-model", "-c", "model_reasoning_effort=medium"}},
		{"--yolo", "", nil},
		{"two words", "", nil},
	} {
		if got := l.Args(c.model, c.effort); !reflect.DeepEqual(got, c.want) {
			t.Errorf("Args(%q, %q) = %q, want %q", c.model, c.effort, got, c.want)
		}
	}
	if got := l.EffortsFor("z-ai/glm-5"); len(got) != 0 {
		t.Errorf("glm-5 levels %q", got)
	}

	// An older host, or an agent with no flag: no pickers, no arguments.
	json.Unmarshal([]byte(`{"models":[{"id":"opus"}],"efforts":["low"]}`), &v)
	if l := ParseAgentLaunch(v); l.CanPick() || l.Args("opus", "low") != nil || l.EffortsFor("opus") != nil {
		t.Errorf("no launch: %+v", l)
	}
	// A template without its placeholder isn't used.
	json.Unmarshal([]byte(`{"models":[],"efforts":["low"],"launch":{"model":["--model"],"effort":["--effort","{effort}"]}}`), &v)
	if l := ParseAgentLaunch(v); l.CanPick() || l.EffortArgs == nil {
		t.Errorf("bad template: %+v", l)
	}
}

func TestShellWords(t *testing.T) {
	if got := ShellWords([]string{"claude", "--model", "opus[1m]", "--effort", "high", "it's"}); got != `claude --model 'opus[1m]' --effort high 'it'\''s'` {
		t.Error(got)
	}
	if got := ShellWords([]string{"pi", ""}); got != "pi ''" {
		t.Error(got)
	}
}
