package app

import "testing"

func TestToolACPDiffs(t *testing.T) {
	for _, tc := range []struct {
		in   string
		want int
	}{
		{`[{"type":"diff","path":"a.go","oldText":"x","newText":"y"},{"type":"text","text":"hi"}]`, 1},
		{`{"type":"diff","path":"a.go","newText":"y"}`, 1},
		{`{"type":"text","text":"hi"}`, 0},
		{`"plain"`, 0},
		{``, 0},
	} {
		if got := len(toolACPDiffs([]byte(tc.in))); got != tc.want {
			t.Errorf("%s: %d diffs, want %d", tc.in, got, tc.want)
		}
	}
}
