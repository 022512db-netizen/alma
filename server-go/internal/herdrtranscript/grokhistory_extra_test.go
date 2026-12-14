package herdrtranscript

import (
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)
func TestGrokExtraToolsSymlinkTitleAndCopyDir(t *testing.T) {
	name, _ := GrokTool("ask_user_question", grokObj(nil))
	if name != "AskUserQuestion" {
		t.Fatalf("ask_user_question mapped to %q", name)
	}
	name, _ = GrokTool("spawn_subagent", grokObj(nil))
	if name != "Agent" {
		t.Fatalf("spawn_subagent mapped to %q", name)
	}

	tmp := t.TempDir()
	realDir := filepath.Join(tmp, "real-proj")
	linkDir := filepath.Join(tmp, "link-proj")
	if err := os.MkdirAll(realDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(realDir, linkDir); err != nil {
		t.Fatal(err)
	}
	evalReal, err := filepath.EvalSymlinks(realDir)
	if err != nil {
		t.Fatal(err)
	}
	sessions := filepath.Join(tmp, "sessions")
	id := "01a1b70d-7cc4-7351-a208-4d06a7d8693f"
	sessDir := filepath.Join(sessions, url.PathEscape(evalReal), id)
	if err := os.MkdirAll(sessDir, 0o755); err != nil {
		t.Fatal(err)
	}
	chat := `{"type":"user","content":"<user_query>\nfix grok\n</user_query>"}` + "\n" +
		`{"type":"assistant","content":"working on it"}` + "\n"
	if err := os.WriteFile(filepath.Join(sessDir, "chat_history.jsonl"), []byte(chat), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sessDir, "summary.json"), []byte(`{"session_summary":"Fix Grok display"}`), 0o644); err != nil {
		t.Fatal(err)
	}

	gotID, ok := GrokSessionIn(linkDir, 0, sessions, false)
	if !ok || gotID != id {
		t.Fatalf("GrokSessionIn(symlink) = (%q, %v), want (%q, true)", gotID, ok, id)
	}
	if title := GrokSessionTitle(id, sessions); title != "Fix Grok display" {
		t.Fatalf("GrokSessionTitle = %q", title)
	}
	outDir := filepath.Join(tmp, "converted")
	copied, ok := GrokHistoryCopyDir(id, sessDir, outDir)
	if !ok {
		t.Fatal("GrokHistoryCopyDir returned false")
	}
	raw, err := os.ReadFile(copied)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "fix grok") || !strings.Contains(string(raw), "working on it") {
		t.Fatalf("unexpected converted transcript: %s", string(raw))
	}
}
