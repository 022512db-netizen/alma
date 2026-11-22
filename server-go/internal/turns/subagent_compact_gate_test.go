package turns

import (
	"testing"

	"github.com/yetone/alma/server-go/ai"
)

func TestSubagentCompactDue(t *testing.T) {
	n := func(v int) *int { return &v }
	step := func(in, out int) []*ai.StepResult {
		return []*ai.StepResult{{Usage: ai.Usage{InputTokens: n(in), OutputTokens: n(out)}}}
	}
	gate := &subagentCompactGate{ContextWindow: 40000, Threshold: 80, Overhead: 500}
	msgs := []ai.ModelMessage{ai.UserMessage("hello")}
	cases := []struct {
		name string
		g    *subagentCompactGate
		o    ai.PrepareStepOptions
		want bool
	}{
		{"no gate asks Node", nil, ai.PrepareStepOptions{StepNumber: 1, Steps: step(100, 20), Messages: msgs}, true},
		{"far under the trigger", gate, ai.PrepareStepOptions{StepNumber: 1, Steps: step(100, 20), Messages: msgs}, false},
		{"over the trigger", gate, ai.PrepareStepOptions{StepNumber: 2, Steps: step(9000, 30), Messages: msgs}, true},
		{"near the trigger asks Node", gate, ai.PrepareStepOptions{StepNumber: 2, Steps: step(7800, 0), Messages: msgs}, true},
		{"overflowed", &subagentCompactGate{ContextWindow: 40000, Threshold: 95, Overhead: 0}, ai.PrepareStepOptions{StepNumber: 2, Steps: step(8500, 0), Messages: msgs}, true},
		{"no usage: the heuristic", gate, ai.PrepareStepOptions{StepNumber: 1, Steps: []*ai.StepResult{{}}, Messages: msgs}, false},
		{"no usage, big overhead", &subagentCompactGate{ContextWindow: 40000, Threshold: 80, Overhead: 7990}, ai.PrepareStepOptions{StepNumber: 1, Messages: msgs}, true},
		{"zero threshold is 80", &subagentCompactGate{ContextWindow: 40000, Overhead: 0}, ai.PrepareStepOptions{StepNumber: 1, Steps: step(100, 0), Messages: msgs}, false},
	}
	for _, c := range cases {
		if got := subagentCompactDue("t", c.g, c.o); got != c.want {
			t.Errorf("%s: due=%v, want %v", c.name, got, c.want)
		}
	}
}
