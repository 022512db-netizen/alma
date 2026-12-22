package herdrtranscript

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// /resume on a session running in the background opens its job in the
// pane, and herdr keeps the session from before /resume: the chat follows
// the job the transcript's last line names, until the talk goes on in the
// pane's own session (Discord: AndyChen1024).
func TestClaudeAttachedFollowsTheOpenedJob(t *testing.T) {
	home := t.TempDir()
	config := filepath.Join(home, ".claude")
	cwd := "/Users/me/proj"
	project := filepath.Join(config, "projects", claudeProjectDir(cwd))
	if err := os.MkdirAll(project, 0o755); err != nil {
		t.Fatal(err)
	}
	old := "11111111-1111-4111-8111-111111111111"
	target := "22222222-2222-4222-8222-222222222222"
	other := "33333333-3333-4333-8333-333333333333"
	write := func(id string, lines ...string) {
		if err := os.WriteFile(filepath.Join(project, id+".jsonl"), []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	job := func(short, id string) {
		dir := filepath.Join(config, "jobs", short)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "state.json"), []byte(`{"sessionId":"`+id+`","name":"fix login","cwd":"`+cwd+`","updatedAt":"2026-12-22T08:00:00.000Z"}`), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(target, `{"type":"user","message":{"role":"user","content":"fix the login"}}`)
	write(other, `{"type":"user","message":{"role":"user","content":"other"}}`)
	job("a1b2c3d4", target)
	job("e5f6a7b8", other)
	opened := `{"type":"system","subtype":"local_command","content":"<local-command-stdout>Opening \"fix login\", running in the background (a1b2c3d4)</local-command-stdout>","sessionId":"` + old + `"}`
	write(old,
		`{"type":"user","message":{"role":"user","content":"hello"}}`,
		`{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"hi"}]}}`,
		`{"type":"user","message":{"role":"user","content":"<command-name>/resume</command-name>"}}`,
		opened,
		`{"type":"continued-in","continuedInSessionId":"`+old+`"}`,
	)
	a := &ClaudeAttached{Home: home}
	if got := a.Session(old, cwd); got != target {
		t.Fatalf("attached: got %q, want %q", got, target)
	}
	if got := a.Session(target, cwd); got != "" {
		t.Fatalf("the job's own session names another: %q", got)
	}
	// Back in the pane's own session: the talk goes on after the line.
	write(old,
		`{"type":"user","message":{"role":"user","content":"<command-name>/resume</command-name>"}}`,
		opened,
		`{"type":"user","message":{"role":"user","content":"and now?"}}`,
	)
	if got := a.Session(old, cwd); got != "" {
		t.Fatalf("back on its own session: got %q", got)
	}
	// A job that is gone, or whose session has no transcript, changes nothing.
	write(old, strings.Replace(opened, "a1b2c3d4", "deadbeef", 1))
	if got := a.Session(old, cwd); got != "" {
		t.Fatalf("unknown job: got %q", got)
	}
	if ClaudeAttachedJob(filepath.Join(project, target+".jsonl")) != "" {
		t.Fatal("a plain transcript names a job")
	}
}
