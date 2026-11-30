package turns

import (
	"encoding/json"
	"testing"

	"github.com/yetone/alma/server-go/ai"
)

// TestStepContextUsage: each finished step of a turn tells the gauge its
// measured context, as the turn-end update does (Discord: tangcuyu).
func TestStepContextUsage(t *testing.T) {
	n := func(v int) *int { return &v }
	w := 272000.0
	cases := []struct {
		name string
		u    ai.Usage
		win  *float64
		want string
	}{
		// OpenAI convention: input includes the cache read
		{"openai", ai.Usage{InputTokens: n(43509), OutputTokens: n(19), InputTokenDetails: ai.InputTokenDetails{CacheReadTokens: n(40000)}}, &w,
			`{"threadId":"th","usagePercent":16,"totalTokens":43528,"contextWindow":272000}`},
		// Anthropic convention: the cache read is apart from input
		{"anthropic", ai.Usage{InputTokens: n(12), OutputTokens: n(300), InputTokenDetails: ai.InputTokenDetails{CacheReadTokens: n(90000)}}, &w,
			`{"threadId":"th","usagePercent":33.2,"totalTokens":90312,"contextWindow":272000}`},
		{"no usage", ai.Usage{}, &w, ""},
		{"zero input", ai.Usage{InputTokens: n(0), OutputTokens: n(5)}, &w, ""},
		{"no window", ai.Usage{InputTokens: n(100)}, nil, ""},
	}
	for _, c := range cases {
		cu, ok := stepContextUsage("th", c.u, c.win)
		if c.want == "" {
			if ok {
				t.Errorf("%s: got an update %v, want none", c.name, cu)
			}
			continue
		}
		b, err := json.Marshal(cu)
		if !ok || err != nil || string(b) != c.want {
			t.Errorf("%s: got %s (ok=%v, err=%v), want %s", c.name, b, ok, err, c.want)
		}
	}
}

// TestEmptyStep: the step an empty stream ends (retried, then given up on)
// leaves the gauge alone; any answer moves it.
func TestEmptyStep(t *testing.T) {
	cases := []struct {
		name    string
		content []ai.StreamPart
		empty   bool
	}{
		{"nothing", nil, true},
		{"blank text", []ai.StreamPart{{Type: "text", Text: " \n"}}, true},
		{"text", []ai.StreamPart{{Type: "text", Text: "hi"}}, false},
		{"reasoning", []ai.StreamPart{{Type: "reasoning", Text: "think"}}, false},
		{"tool call", []ai.StreamPart{{Type: "tool-call", ToolCallID: "c1", ToolName: "Read"}}, false},
	}
	for _, c := range cases {
		if got := emptyStep(&ai.StepResult{Content: c.content}); got != c.empty {
			t.Errorf("%s: emptyStep = %v, want %v", c.name, got, c.empty)
		}
	}
}

// TestPendingContextUsage: when a mid-turn compaction starts, the gauge is
// shown the size that fired it (the previous request plus the tool results
// it returned), not the previous request alone — it read 65% (323,411 of
// 500,000) under "compacts at 80%" while compacting (Discord: tangcuyu).
func TestPendingContextUsage(t *testing.T) {
	cu, ok := pendingContextUsage("th", 323411+77000+50, 500000)
	b, _ := json.Marshal(cu)
	if want := `{"threadId":"th","usagePercent":80.1,"totalTokens":400461,"contextWindow":500000}`; !ok || string(b) != want {
		t.Fatalf("got %s (ok=%v), want %s", b, ok, want)
	}
	for _, c := range []struct {
		id              string
		current, window float64
	}{{"", 1, 1}, {"th", 0, 500000}, {"th", 1000, 0}} {
		if _, ok := pendingContextUsage(c.id, c.current, c.window); ok {
			t.Errorf("%+v: got an update, want none", c)
		}
	}
}
