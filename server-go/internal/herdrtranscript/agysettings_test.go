package herdrtranscript

import (
	"os"
	"path/filepath"
	"testing"
)

// TestAgySettingsLive is the composer's model, effort and mode for an agy
// chat (X: @liukaybee): the transcript's latest turn, with what the
// process's log set since laid over it.
func TestAgySettingsLive(t *testing.T) {
	t.Cleanup(agyResetForTest)
	agyResetForTest()
	root := t.TempDir()
	id := "7d1c3b52-6a0e-4c4f-9a51-2f3e8d9b0a11"
	logs := filepath.Join(root, "brain", id, ".system_generated", "logs")
	if err := os.MkdirAll(logs, 0o755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(logs, "transcript.jsonl")
	write := func(p, s string) {
		t.Helper()
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	appendTo := func(p, s string) {
		t.Helper()
		f, err := os.OpenFile(p, os.O_APPEND|os.O_WRONLY, 0)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if _, err := f.WriteString(s); err != nil {
			t.Fatal(err)
		}
	}
	write(file, `{"type":"PLANNER_RESPONSE","model":"gemini-4-neon-high","input_tokens":400,"cache_read_tokens":100}`+"\n")
	tr := &Transcript{Path: file, Format: Agy}
	check := func(model, effort, mode string) {
		t.Helper()
		s, err := tr.AgentSettings()
		if err != nil {
			t.Fatal(err)
		}
		got := [3]string{}
		for i, p := range []*string{s.Model, s.Effort, s.PermissionMode} {
			if p != nil {
				got[i] = *p
			}
		}
		if got != [3]string{model, effort, mode} {
			t.Fatalf("got %q, want %q", got, [3]string{model, effort, mode})
		}
		if s.ContextTokens == nil || *s.ContextTokens != 500 {
			t.Fatalf("context %v", s.ContextTokens)
		}
	}
	check("gemini-4-neon", "high", "")
	if err := os.Mkdir(filepath.Join(root, "log"), 0o755); err != nil {
		t.Fatal(err)
	}
	live := filepath.Join(root, "log", "cli-20261211_170157.log")
	write(live, "I1211 server.go:3345] Starting language server process with pid 2\n"+
		`I1211 model_config_manager.go:379] Propagating selected model override to backend: label="Gemini 4 Neon (High)"`+"\n"+
		"I1211 conversation_manager.go:1788] Streaming conversation "+id+"\n")
	check("Gemini 4 Neon", "high", "")
	appendTo(live, `I1211 model_config_manager.go:379] Propagating selected model override to backend: label="Gemini 4 Hydrogen (XHigh)"`+"\nI1211 manager.go:2051] SetCycleMode called: accept-edits\n")
	check("Gemini 4 Hydrogen", "xhigh", "acceptEdits")
	appendTo(live, "I1211 manager.go:2051] SetCycleMode called: \n")
	check("Gemini 4 Hydrogen", "xhigh", "default")
}
