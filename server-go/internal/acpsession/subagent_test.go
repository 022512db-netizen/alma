package acpsession

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestSubagentTranscripts(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	const session = "11111111-2222-3333-4444-555555555555"
	home := t.TempDir()
	dir := filepath.Join(home, ".claude", "projects", "-work-app", session, "subagents")
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.MkdirAll(dir, 0o755))
	write := func(name, s string) { must(os.WriteFile(filepath.Join(dir, name), []byte(s), 0o644)) }
	write("agent-a1.meta.json", `{"toolUseId":"toolu_other"}`)
	write("agent-a1.jsonl", "")
	write("agent-a2.meta.json", `{"toolUseId":"toolu_task"}`)
	write("agent-a3.meta.json", `{"toolUse`)

	if got := FindSubagentTranscript(session, "toolu_task", home); got != "" {
		t.Fatal(got)
	}
	file := filepath.Join(dir, "agent-a2.jsonl")
	write("agent-a2.jsonl", "")
	if got := FindSubagentTranscript(session, "toolu_task", home); got != file {
		t.Fatal(got)
	}
	if FindSubagentTranscript("../x", "toolu_task", home) != "" {
		t.Fatal("traversal")
	}

	assistant := func(uuid string, content ...any) string {
		b, _ := json.Marshal(map[string]any{"type": "assistant", "uuid": uuid, "isSidechain": true, "message": map[string]any{"content": content}})
		return string(b) + "\n"
	}
	write("agent-a2.jsonl", `{"type":"user","message":{"content":"do it"}}`+"\n"+
		assistant("u1", map[string]any{"type": "thinking", "thinking": "First check the backend."}, map[string]any{"type": "tool_use", "id": "t1", "name": "Bash", "input": map[string]any{}}))
	r := NewSubagentTranscriptReader(session, "toolu_task", home)
	if got := r.Read(1000); !reflect.DeepEqual(got, []SubagentBlock{{"u1:0", "reasoning", "First check the backend."}}) {
		t.Fatal(got)
	}
	if got := r.Read(2000); len(got) != 0 {
		t.Fatal(got)
	}
	next := assistant("u2", map[string]any{"type": "text", "text": "Deployed and verified — 好."}, map[string]any{"type": "text", "text": "  "})
	appendS := func(s string) {
		f, err := os.OpenFile(file, os.O_APPEND|os.O_WRONLY, 0)
		must(err)
		_, err = f.WriteString(s)
		must(err)
		f.Close()
	}
	appendS(next[:20])
	if got := r.Read(3000); len(got) != 0 {
		t.Fatal(got)
	}
	appendS(next[20:])
	if got := r.Read(4000); !reflect.DeepEqual(got, []SubagentBlock{{"u2:0", "text", "Deployed and verified — 好."}}) {
		t.Fatal(got)
	}
	// The same record written again (a retry) is not returned twice.
	appendS(next)
	if got := r.Read(5000); len(got) != 0 {
		t.Fatal(got)
	}
}

func TestSubagentReaderLookupThrottle(t *testing.T) {
	home := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	r := NewSubagentTranscriptReader("s1", "toolu", home)
	if len(r.Read(1000)) != 0 || r.lastLookup != 1000 {
		t.Fatal("first lookup")
	}
	r.Read(1200)
	if r.lastLookup != 1000 {
		t.Fatal("looked up within 500ms")
	}
	r.Read(1500)
	if r.lastLookup != 1500 {
		t.Fatal("no retry after 500ms")
	}
}
