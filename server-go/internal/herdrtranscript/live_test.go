package herdrtranscript

import (
	"os"
	"path/filepath"
	"strings"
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

func TestParsePiCustomMessage(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "s.jsonl")
	lines := strings.Join([]string{
		`{"type":"custom_message","id":"cm1","parentId":null,"timestamp":"2026-10-29T01:00:00.000Z","customType":"ext","content":"Extension note","display":true}`,
		`{"type":"custom_message","id":"cm2","parentId":"cm1","timestamp":"2026-10-29T01:00:01.000Z","customType":"ext","content":[{"type":"text","text":"Line 1"},{"type":"text","text":"Line 2"}],"display":true}`,
		`{"type":"custom_message","id":"cm3","parentId":"cm2","timestamp":"2026-10-29T01:00:02.000Z","customType":"ext","content":"Hidden","display":false}`,
	}, "\n") + "\n"
	if err := os.WriteFile(file, []byte(lines), 0o600); err != nil {
		t.Fatal(err)
	}
	tr := &Transcript{Path: file, Format: Pi}
	page, err := tr.ReadBefore(-1, 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 2 {
		t.Fatalf("got %d items, want 2: %+v", len(page.Items), page.Items)
	}
	if page.Items[0].ID != "cm1" || page.Items[0].Kind != "notice" || page.Items[0].Text != "Extension note" {
		t.Fatalf("item[0] = %+v", page.Items[0])
	}
	if page.Items[1].ID != "cm2" || page.Items[1].Kind != "notice" || page.Items[1].Text != "Line 1\nLine 2" {
		t.Fatalf("item[1] = %+v", page.Items[1])
	}
}
