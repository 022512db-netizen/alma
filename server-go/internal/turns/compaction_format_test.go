package turns

import (
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

func TestJSPrefixUTF16(t *testing.T) {
	for _, c := range []struct {
		s    string
		n    int
		want string
		ok   bool
	}{
		{"abc", 2, "ab", true},
		{"abc", 9, "abc", true},
		{"a😀b", 3, "a😀", true},
		{"a😀b", 2, "", false}, // inside the surrogate pair
		{"é😀", 1, "é", true},
	} {
		got, ok := jsPrefix(c.s, c.n)
		if got != c.want || ok != c.ok {
			t.Errorf("jsPrefix(%q, %d) = %q %v", c.s, c.n, got, ok)
		}
	}
	if s, ok := jsSuffix("a😀b", 3); s != "b" || !ok {
		t.Errorf("jsSuffix %q %v", s, ok)
	}
}

func c4Msgs(t *testing.T, raw string) []any {
	t.Helper()
	v, err := jsonx.Parse([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	return v.([]any)
}

func TestKeepIndexByTurns(t *testing.T) {
	msgs := c4Msgs(t, `[
		{"role":"user","content":"<context_summary>old</context_summary>"},
		{"role":"user","content":"one"},
		{"role":"assistant","content":"r1"},
		{"role":"user","content":"two"},
		{"role":"assistant","content":"r2"},
		{"role":"tool","content":[]},
		{"role":"user","content":"three"}
	]`)
	for _, c := range []struct {
		k    float64
		want int
	}{{0, 7}, {1, 6}, {2, 3}, {3, 1}, {9, 0}} {
		got, err := keepIndexByTurns(msgs, c.k)
		if err != nil || got != c.want {
			t.Errorf("keepIndexByTurns(k=%v) = %d %v, want %d", c.k, got, err, c.want)
		}
	}
}

func TestFirstToolCallIDOfKeptTail(t *testing.T) {
	if got := firstToolCallIDOfKeptTail(c4Msgs(t, `[{"role":"user","content":"x"}]`)); got != nil {
		t.Fatalf("no call: %v", got)
	}
	msgs := c4Msgs(t, `[{"role":"assistant","content":[{"type":"text","text":"a"},{"type":"tool-call","toolCallId":"c1","toolName":"Bash","input":{}}]},
		{"role":"assistant","content":[{"type":"tool-call","toolCallId":"c2","toolName":"Bash","input":{}}]}]`)
	if got := firstToolCallIDOfKeptTail(msgs); got != "c1" {
		t.Fatalf("first call: %v", got)
	}
}
