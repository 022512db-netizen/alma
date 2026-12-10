package herdrtranscript

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// What the port would hand to Node (a value of a type the TypeScript would
// coerce) is read on Go when Node's herdr routes are off: handed to Node
// there, the chat ended in "The computer answered with HTTP 404"
// (Discord: Zhu_Low_Key).
func TestLenientReadsWhatNodeWouldHaveTaken(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "s.jsonl")
	body := strings.Join([]string{
		`{"type":"session","id":"s1","cwd":"/w"}`,
		`{"type":"message","id":"m1","message":{"role":"user","content":[{"type":"text","text":"run it"}]}}`,
		`{"type":"message","id":"m2","message":{"role":"assistant","content":[{"type":"text","text":"Trying."}],"stopReason":"error","errorMessage":{"status":529,"message":"overloaded"}}}`,
		`{"type":"message","id":"m3","message":{"role":"bashExecution","command":42,"output":["a","b"],"exitCode":0}}`,
	}, "\n") + "\n"
	if err := os.WriteFile(file, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	tr := &Transcript{Path: file, Format: Pi, Images: NewImageStore(filepath.Join(dir, "img"))}
	if _, err := tr.ReadBefore(-1, 60); err != ErrUnsure {
		t.Fatalf("with Node: err %v, want ErrUnsure", err)
	}
	SetLenient(true)
	defer SetLenient(false)
	page, err := tr.ReadBefore(-1, 60)
	if err != nil {
		t.Fatal(err)
	}
	var texts []string
	for _, it := range page.Items {
		texts = append(texts, it.Kind+":"+it.Text)
	}
	all := strings.Join(texts, "\n")
	if !strings.Contains(all, "user:run it") || !strings.Contains(all, `"overloaded"`) {
		t.Fatalf("items:\n%s", all)
	}
	if _, err := tr.AgentSettings(); err != nil {
		t.Fatal(err)
	}
}

// opencode's and Grok Build's copies are Claude Code's lines: read as such,
// where the chat route used to hand them to Node (a 404 with herdr on Go).
func TestOpenCodeAndGrokCopiesReadAsClaude(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "c.jsonl")
	body := strings.Join([]string{
		`{"type":"user","uuid":"u1","timestamp":"2026-12-10T01:00:00.000Z","cwd":"/w","message":{"role":"user","content":"hello"}}`,
		`{"type":"assistant","uuid":"a1","timestamp":"2026-12-10T01:00:01.000Z","cwd":"/w","message":{"role":"assistant","model":"opencode/big-pickle","content":[{"type":"text","text":"hi there"}]}}`,
	}, "\n") + "\n"
	if err := os.WriteFile(file, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{OpenCode, Grok} {
		tr := &Transcript{Path: file, Format: f}
		page, err := tr.ReadBefore(-1, 60)
		if err != nil {
			t.Fatal(f, err)
		}
		if len(page.Items) != 2 || page.Items[1].Text != "hi there" {
			t.Fatalf("%s: %+v", f, page.Items)
		}
		s, err := tr.AgentSettings()
		if err != nil {
			t.Fatal(f, err)
		}
		if s.Model == nil || *s.Model != "opencode/big-pickle" || s.Cwd == nil || *s.Cwd != "/w" {
			t.Fatalf("%s settings: %+v", f, s)
		}
		if q, err := tr.PendingQueue(); err != nil || len(q) != 0 {
			t.Fatalf("%s queue: %v %v", f, q, err)
		}
	}
}
