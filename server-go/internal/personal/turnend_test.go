package personal

import (
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// A content filter's cut, a turn left on a tool call and a reply cut at
// the output limit are no conclusion (Discord: 南京最清纯).
func TestTurnEndFailure(t *testing.T) {
	for _, c := range []struct {
		reason string
		want   string
	}{
		{"content_filter", "content filter"},
		{"content-filter", "content filter"},
		{"SAFETY", "content filter"},
		{"tool_calls", "tool call"},
		{"tool-calls", "tool call"},
		{"length", "output limit"},
		{"stop", ""},
		{"end_turn", ""},
		{"", ""},
	} {
		got := TurnEndFailure(c.reason, false)
		if (c.want == "") != (got == "") || !strings.Contains(got, c.want) {
			t.Errorf("TurnEndFailure(%q) = %q, want %q", c.reason, got, c.want)
		}
	}
	if got := TurnEndFailure("content_filter", true); !strings.Contains(got, "内容过滤") {
		t.Errorf("zh: %q", got)
	}
}

// A run that handed its answer over through AttemptCompletion ends on that
// tool call (Gemini's finish reason tool_calls) and is done, not "stopped on
// a tool call" (Discord: iamguantik).
func TestEndedOnCompletion(t *testing.T) {
	text := `[{"type":"text","text":"Looking."},{"type":"tool-Bash","input":{},"output":"ok"},{"type":"tool-AttemptCompletion","input":{"result":"Found 3 flights."},"output":{"result":"Found 3 flights."}}]`
	v, err := jsonx.Parse([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	parts := v.([]any)
	if !EndedOnCompletion(parts) {
		t.Errorf("completion last: want true")
	}
	if EndedOnCompletion(parts[:2]) {
		t.Errorf("bash last: want false")
	}
	if EndedOnCompletion([]any{parts[2], parts[1]}) {
		t.Errorf("completion then bash: want false")
	}
	empty, _ := jsonx.Parse([]byte(`[{"type":"tool-AttemptCompletion","input":{}}]`))
	if EndedOnCompletion(empty.([]any)) {
		t.Errorf("no result: want false")
	}
	if got := TurnEndFailureOf("tool_calls", true, true); got != "" {
		t.Errorf("completed tool_calls: %q", got)
	}
	if got := TurnEndFailureOf("tool_calls", false, false); !strings.Contains(got, "tool call") {
		t.Errorf("plain tool_calls: %q", got)
	}
	if got := TurnEndFailureOf("content_filter", false, true); !strings.Contains(got, "content filter") {
		t.Errorf("filter still fails: %q", got)
	}
}
