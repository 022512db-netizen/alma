package herdrtranscript

import (
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// parseClaudeSessionFile's cases (electron/herdr/claude-session.test.ts).
func TestParseSessionFile(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{`{"sessionId":"abcdefgh","cwd":"/x"}`, `{"sessionId":"abcdefgh","cwd":"/x"}`},
		// A shorter rewrite over a longer one: the old tail after the object.
		{`{"sessionId":"abcdefgh","cwd":"/x","s":{"a":"}"}}"status":"idle"}}`, `{"sessionId":"abcdefgh","cwd":"/x","s":{"a":"}"}}`},
		{`{"a":"q\"}","b":[1,{"c":2}]}xx`, `{"a":"q\"}","b":[1,{"c":2}]}`},
		{`  {"a":1}}`, `{"a":1}`},
		{`[1,2]`, ``},
		{`null`, ``},
		{`{"a":`, ``},
		{`no json`, ``},
		{`{"a":tru}x`, ``},
		{``, ``},
	} {
		o, ok := parseSessionFile(c.in)
		got := ""
		if ok {
			got = jsonx.MarshalString(o)
		}
		if got != c.want {
			t.Errorf("%q: %q", c.in, got)
		}
	}
}

// readBefore's first chunk: Math.min(2 MB, Math.max(64 KB, want * 8 KB)).
func TestFirstChunk(t *testing.T) {
	for want, chunk := range map[int]int64{-3: 64 << 10, 0: 64 << 10, 1: 64 << 10, 8: 64 << 10, 9: 72 << 10, 100: 800 << 10, 256: 2 << 20, 1 << 40: 2 << 20} {
		if got := firstChunk(want); got != chunk {
			t.Errorf("%d: %d", want, got)
		}
	}
}
