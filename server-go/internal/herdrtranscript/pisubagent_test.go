package herdrtranscript

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFindPiSubagent(t *testing.T) {
	dir := t.TempDir()
	session := filepath.Join(dir, "main.jsonl")
	line := func(v any) string { b, _ := json.Marshal(v); return string(b) }
	type m = map[string]any
	child := func(file, prompt string) {
		_ = os.MkdirAll(filepath.Dir(file), 0o755)
		_ = os.WriteFile(file, []byte(strings.Join([]string{
			line(m{"type": "session", "version": 3, "id": filepath.Base(file), "cwd": dir, "parentSession": session}),
			line(m{"type": "message", "id": "m1", "parentId": nil, "message": m{"role": "user", "content": []any{m{"type": "text", "text": prompt}}, "timestamp": 1}}),
			line(m{"type": "message", "id": "m2", "parentId": "m1", "message": m{"role": "assistant", "content": []any{m{"type": "text", "text": "found it"}}, "timestamp": 2}}),
		}, "\n")+"\n"), 0o644)
	}
	bg := filepath.Join(dir, "S1", "bg.jsonl")
	fg := filepath.Join(dir, "S1", "fg.jsonl")
	child(bg, "look for x")
	child(fg, "scan y")
	call := func(id string, args m) string {
		return line(m{"type": "message", "id": "a" + id, "message": m{"role": "assistant", "content": []any{m{"type": "toolCall", "id": id, "name": "Agent", "arguments": args}}}})
	}
	record := func(status string) string {
		return line(m{"type": "custom", "customType": "subagents:record", "data": m{"id": "ag1", "type": "Explore", "description": "Dig", "status": status, "startedAt": 1, "sessionFile": bg}})
	}
	_ = os.WriteFile(session, []byte(strings.Join([]string{
		line(m{"type": "session", "version": 3, "id": "S1", "cwd": dir}),
		call("call_bg", m{"description": "Dig", "prompt": "look for x", "subagent_type": "Explore", "run_in_background": true}),
		line(m{"type": "message", "id": "r1", "message": m{"role": "toolResult", "toolCallId": "call_bg", "toolName": "Agent", "content": []any{m{"type": "text", "text": "Agent started in background."}}, "details": m{"agentId": "ag1", "status": "background"}}}),
		record("running"),
		call("call_fg", m{"description": "Scan", "prompt": "scan y", "subagent_type": "general-purpose"}),
	}, "\n")+"\n"), 0o644)

	if a, err := FindPiSubagent(session, "call_none"); err != nil || a != nil {
		t.Fatalf("unknown call: %+v %v", a, err)
	}
	a, err := FindPiSubagent(session, "call_bg")
	if err != nil || a == nil || a.File != bg || a.AgentType != "Explore" || a.Description != "Dig" || a.Finished {
		t.Fatalf("background: %+v %v", a, err)
	}
	a, err = FindPiSubagent(session, "call_fg")
	if err != nil || a == nil || a.File != fg || a.AgentType != "general-purpose" || a.Description != "Scan" || a.Finished {
		t.Fatalf("foreground: %+v %v", a, err)
	}
	f, _ := os.OpenFile(session, os.O_APPEND|os.O_WRONLY, 0)
	_, _ = f.WriteString(record("completed") + "\n")
	_ = f.Close()
	if a, _ = FindPiSubagent(session, "call_bg"); a == nil || !a.Finished {
		t.Fatalf("completed: %+v", a)
	}
	page, err := (&Transcript{Path: bg, Format: Pi}).ReadBefore(-1, 10)
	if err != nil {
		t.Fatal(err)
	}
	var kinds []string
	for _, it := range page.Items {
		kinds = append(kinds, it.Kind)
	}
	if got := strings.Join(kinds, ","); got != "user,assistant" {
		t.Fatalf("items %q", got)
	}
}
