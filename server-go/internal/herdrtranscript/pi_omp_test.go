package herdrtranscript

import (
	"bytes"
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOmpTranscriptParsingAndSettings(t *testing.T) {
	home := t.TempDir()
	sessionsDir := filepath.Join(home, ".omp", "agent", "sessions", "-proj")
	blobsDir := filepath.Join(home, ".omp", "agent", "blobs")
	if err := os.MkdirAll(sessionsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(blobsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	rawPng, err := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+ip1sAAAAASUVORK5CYII=")
	if err != nil {
		t.Fatal(err)
	}
	hash := strings.Repeat("a", 64)
	if err := os.WriteFile(filepath.Join(blobsDir, hash), rawPng, 0o600); err != nil {
		t.Fatal(err)
	}
	missingHash := strings.Repeat("b", 64)

	lines := []string{
		`{"type":"title","v":1,"title":"","updatedAt":"2026-12-16T07:37:35.903Z"}`,
		`{"type":"session","version":3,"id":"01a27dc9-059f-77de-aa4a-acc36aa62d26","timestamp":"2026-12-16T07:37:35.903Z","cwd":"/work/proj"}`,
		`{"type":"model_change","id":"m1","timestamp":"2026-12-16T07:37:36.000Z","model":"magpie/auto/gemini-4-neon"}`,
		`{"type":"thinking_level_change","id":"t1","timestamp":"2026-12-16T07:37:36.001Z","thinkingLevel":"high"}`,
		`{"type":"message","id":"u-blob","timestamp":"2026-12-16T07:37:37.000Z","message":{"role":"user","content":[{"type":"text","text":" "},{"type":"image","data":"blob:sha256:` + hash + `","mimeType":"image/png"},{"type":"image","data":"blob:sha256:` + missingHash + `","mimeType":"image/png"}]}}`,
		`{"type":"message","id":"a1","timestamp":"2026-12-16T07:37:45.000Z","message":{"role":"assistant","model":"auto/gemini-4-neon","usage":{"input":30476,"output":654,"cacheRead":12000,"cacheWrite":0},"stopReason":"toolUse","content":[{"type":"toolCall","id":"c-edit","name":"edit","arguments":{"i":"Fix a.ts","input":"@@:open src/a.ts\n@@:find\nold\n@@:rep\nnew"}},{"type":"toolCall","id":"c-multi","name":"edit","arguments":{"input":"@@:open src/x.ts\n@@:find\na\n@@:rep\nb"}},{"type":"toolCall","id":"c-find","name":"find","arguments":{"query":"herdr chat render","path":"src"}},{"type":"toolCall","id":"c-todo","name":"todo","arguments":{"op":"init","list":[{"phase":"Fix","items":["Step A","Step B"]}]}},{"type":"toolCall","id":"c-bash","name":"bash","arguments":{"i":"Run unit tests","command":"go test ./..."}},{"type":"toolCall","id":"c-eval","name":"eval","arguments":{"language":"py","title":"Inspect session","code":"print(1)"}}]}}`,
		`{"type":"message","id":"r-edit","timestamp":"2026-12-16T07:37:46.000Z","message":{"role":"toolResult","toolCallId":"c-edit","toolName":"edit","content":[{"type":"text","text":"ok"}],"details":{"path":"/work/proj/src/a.ts","diff":" 1|ctx\n-2|old\n+2|new\n 3|end","snapshotsPruned":true}}}`,
		`{"type":"message","id":"r-multi","timestamp":"2026-12-16T07:37:47.000Z","message":{"role":"toolResult","toolCallId":"c-multi","toolName":"edit","content":[{"type":"text","text":"ok"}],"details":{"perFileResults":[{"path":"/work/proj/src/x.ts","diff":" 1|k\n-2|a\n+2|b"},{"path":"/work/proj/src/y.ts","diff":" 10|m\n-11|c\n+11|d"}]}}}`,
		`{"type":"message","id":"a2","timestamp":"2026-12-16T07:37:50.000Z","message":{"role":"assistant","model":"auto/gemini-4-neon","usage":{"input":0,"output":0,"cacheRead":1,"cacheWrite":0,"totalTokens":1},"stopReason":"toolUse","content":[{"type":"toolCall","id":"c-read","name":"read","arguments":{"path":"src/a.ts"}}]}}`,
		`{"type":"custom_message","id":"cm-bg","timestamp":"2026-12-16T07:38:00.000Z","customType":"async-result","display":true,"content":"<system-notice>\nBackground job go-test (go test ./...) has completed.\nResume your work.\n</system-notice>"}`,
		`{"type":"custom_message","id":"cm-fail","timestamp":"2026-12-16T07:38:01.000Z","customType":"async-result","display":true,"details":{"jobs":[{"jobId":"build-1","type":"bash","status":"failed","exitCode":2}]},"content":"<system-notice>\nBackground job build-1 (pnpm build) has completed.\n[exit code 2]\n</system-notice>"}`,
	}
	file := filepath.Join(sessionsDir, "2026-12-16T07-37-35-903Z_01a27dc9-059f-77de-aa4a-acc36aa62d26.jsonl")
	if err := os.WriteFile(file, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	imgs := NewImageStore(filepath.Join(home, "img"))
	tr := &Transcript{Path: file, Format: Pi, Images: imgs}

	page, err := tr.ReadBefore(-1, 100)
	if err != nil {
		t.Fatalf("ReadBefore failed: %v", err)
	}
	if len(page.Items) == 0 || page.Items[0].Kind != "user" || len(page.Items[0].Images) != 1 {
		t.Fatalf("expected user image-only item with 1 resolved blob, got %+v", page.Items)
	}
	storedName := strings.TrimPrefix(page.Items[0].Images[0].URL, ImagePrefix)
	gotBytes, err := os.ReadFile(imgs.File(storedName))
	if err != nil || !bytes.Equal(gotBytes, rawPng) {
		t.Fatalf("stored blob image mismatch: err=%v len=%d", err, len(gotBytes))
	}

	var tools []*Tool
	var notices []string
	for _, it := range page.Items {
		if it.Kind == "tool" && it.Tool != nil {
			tools = append(tools, it.Tool)
		}
		if it.Kind == "notice" {
			notices = append(notices, it.Text)
		}
	}
	if len(tools) != 7 {
		t.Fatalf("got %d tools, want 7", len(tools))
	}
	if tools[0].name() != "Edit" || tools[0].vals["summary"] != "src/a.ts" ||
		get(tools[0].vals["input"], "old_string") != "ctx\nold\nend" ||
		get(tools[0].vals["input"], "new_string") != "ctx\nnew\nend" {
		t.Fatalf("pruned edit reconstruction failed: %+v", tools[0].vals)
	}
	if tools[1].name() != "MultiEdit" {
		t.Fatalf("multi-file edit not upgraded to MultiEdit: %+v", tools[1].vals)
	}
	edits, _ := get(tools[1].vals["input"], "edits").([]any)
	if len(edits) != 2 || get(edits[0], "file_path") != "/work/proj/src/x.ts" || get(edits[1], "file_path") != "/work/proj/src/y.ts" {
		t.Fatalf("multi-file edits = %+v", edits)
	}
	if tools[2].name() != "Glob" || tools[2].vals["summary"] != "herdr chat render" {
		t.Fatalf("find tool = %+v", tools[2].vals)
	}
	if todos, _ := get(tools[3].vals["input"], "todos").([]any); tools[3].name() != "TodoWrite" || len(todos) != 2 {
		t.Fatalf("phased todo = %+v", tools[3].vals)
	}
	if tools[4].name() != "Bash" || tools[4].vals["summary"] != "Run unit tests" {
		t.Fatalf("bash intent = %+v", tools[4].vals)
	}
	if tools[5].name() != "eval" || tools[5].vals["summary"] != "Inspect session" {
		t.Fatalf("eval summary = %+v", tools[5].vals)
	}
	if len(notices) != 2 || notices[0] != `Background command "go-test" completed` || notices[1] != `Background command "build-1" failed (exit code 2)` {
		t.Fatalf("notices = %q", notices)
	}

	settings, err := tr.AgentSettings()
	if err != nil {
		t.Fatalf("AgentSettings failed: %v", err)
	}
	if settings.Cwd == nil || *settings.Cwd != "/work/proj" ||
		settings.Model == nil || *settings.Model != "auto/gemini-4-neon" ||
		settings.Effort == nil || *settings.Effort != "high" ||
		settings.ContextTokens == nil || *settings.ContextTokens != 42476 {
		t.Fatalf("settings = %+v (cwd=%v model=%v effort=%v ctx=%v)", settings, settings.Cwd, settings.Model, settings.Effort, settings.ContextTokens)
	}
}

func TestSyncPiLiveExtensionsOmp(t *testing.T) {
	home := t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, ".pi", "agent"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(home, ".omp", "agent"), 0o755); err != nil {
		t.Fatal(err)
	}
	written := SyncPiLiveExtensions(true, home)
	if len(written) != 2 {
		t.Fatalf("SyncPiLiveExtensions(true) = %v, want 2 files", written)
	}
	if again := SyncPiLiveExtensions(true, home); len(again) != 0 {
		t.Fatalf("idempotent sync wrote again: %v", again)
	}
	removed := SyncPiLiveExtensions(false, home)
	if len(removed) != 2 {
		t.Fatalf("SyncPiLiveExtensions(false) = %v, want 2 files", removed)
	}
}
