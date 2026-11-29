package herdrtranscript

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLastIndexBeforeAcrossChunks(t *testing.T) {
	f, err := os.CreateTemp(t.TempDir(), "scan")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	needle := []byte("NEEDLE-123")
	body := bytes.Repeat([]byte("x"), 3*scanChunk)
	// Across the boundary of the last chunk read.
	at := len(body) - scanChunk - 4
	copy(body[at:], needle)
	if _, err := f.Write(body); err != nil {
		t.Fatal(err)
	}
	got, err := lastIndexBefore(f, needle, int64(len(body)))
	if err != nil || got != int64(at) {
		t.Fatalf("got %d, %v; want %d", got, err, at)
	}
	if got, _ := lastIndexBefore(f, needle, int64(at+len(needle)-1)); got != -1 {
		t.Fatalf("a needle past the limit was found at %d", got)
	}
}

func TestBackgroundCallFarBack(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "s.jsonl")
	var b strings.Builder
	b.WriteString(`{"type":"assistant","timestamp":"2026-11-29T10:00:00Z","message":{"content":[{"type":"tool_use","id":"toolu_far","name":"Bash","input":{"command":"sleep 99"}}]}}` + "\n")
	b.WriteString(`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"toolu_far","content":"Command running in background with ID: job42"}]}}` + "\n")
	pad := `{"type":"assistant","message":{"content":[{"type":"text","text":"` + strings.Repeat("y", 1<<20) + `"}]}}` + "\n"
	for range 10 {
		b.WriteString(pad)
	}
	// A later mention of the id in text, not a result: skipped.
	b.WriteString(`{"type":"assistant","message":{"content":[{"type":"text","text":"started with ID: job42"}]}}` + "\n")
	if err := os.WriteFile(path, []byte(b.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	tr := &Transcript{Path: path}
	c := tr.findBackgroundCall("job42", "")
	if c == nil || c.name != "Bash" || !c.hasTime || c.time != "2026-11-29T10:00:00Z" {
		t.Fatalf("call = %+v", c)
	}
	if c := tr.findBackgroundCall("job42", "toolu_far"); c == nil || c.name != "Bash" {
		t.Fatalf("known use: call = %+v", c)
	}
	if c := tr.findBackgroundCall("nope", ""); c != nil {
		t.Fatalf("missing job: call = %+v", c)
	}
}
