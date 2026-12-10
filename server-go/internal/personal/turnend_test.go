package personal

import (
	"strings"
	"testing"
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
