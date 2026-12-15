package herdrtranscript

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func agyTestLine(t *testing.T, m map[string]any) string {
	t.Helper()
	b, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestAgyFullMidMessageTruncationWithoutTruncatedFields(t *testing.T) {
	dir := t.TempDir()
	compactPath := filepath.Join(dir, "transcript.jsonl")
	fullPath := filepath.Join(dir, "transcript_full.jsonl")

	fullContent := "const hrt_abstime spoolup_us = _spool\n" + strings.Repeat("middle line of code\n", 150) + "透 (fall through) 执行下一个 case\"**"
	compactContent := "const hrt_abstime spoolup_us = _spool\n\n<truncated 2740 bytes>\n透 (fall through) 执行下一个 case\"**"
	fullThinking := "first thought\n" + strings.Repeat("reasoning ", 200) + "final thought"
	compactThinking := "first thought\n<truncated 1800 bytes>\nfinal thought"
	fullToolResult := "Created At: 2026-12-15T10:00:00Z\nCompleted At: 2026-12-15T10:00:01Z\n\nline1\n" + strings.Repeat("output\n", 200) + "TAIL_END"
	compactToolResult := "Created At: 2026-12-15T10:00:00Z\nCompleted At: 2026-12-15T10:00:01Z\n\nline1\n<truncated 1400 bytes>\nTAIL_END"

	compactLines := []string{
		agyTestLine(t, map[string]any{
			"step_index": 0, "source": "USER_EXPLICIT", "type": "USER_INPUT", "status": "DONE",
			"created_at": "2026-12-15T10:00:00Z", "content": "<USER_REQUEST>\nexplain\n</USER_REQUEST>",
		}),
		// No truncated_fields property at all, yet content & thinking have <truncated N bytes>.
		agyTestLine(t, map[string]any{
			"step_index": 1, "source": "MODEL", "type": "PLANNER_RESPONSE", "status": "DONE",
			"created_at": "2026-12-15T10:00:01Z",
			"thinking":   compactThinking,
			"content":    compactContent,
			"tool_calls": []any{map[string]any{
				"name": "run_command",
				"args": map[string]any{"CommandLine": `"echo <truncated 900 bytes>"`},
			}},
		}),
		agyTestLine(t, map[string]any{
			"step_index": 2, "source": "MODEL", "type": "GENERIC", "status": "DONE",
			"created_at": "2026-12-15T10:00:02Z",
			"content":    compactToolResult,
		}),
	}
	fullLines := []string{
		compactLines[0],
		agyTestLine(t, map[string]any{
			"step_index": 1, "source": "MODEL", "type": "PLANNER_RESPONSE", "status": "DONE",
			"created_at": "2026-12-15T10:00:01Z",
			"thinking":   fullThinking,
			"content":    fullContent,
			"tool_calls": []any{map[string]any{
				"name": "run_command",
				"args": map[string]any{"CommandLine": `"echo full_command_value"`},
			}},
		}),
		agyTestLine(t, map[string]any{
			"step_index": 2, "source": "MODEL", "type": "GENERIC", "status": "DONE",
			"created_at": "2026-12-15T10:00:02Z",
			"content":    fullToolResult,
		}),
	}
	if err := os.WriteFile(compactPath, []byte(strings.Join(compactLines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(fullPath, []byte(strings.Join(fullLines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	tr := Transcript{Path: compactPath, Format: Agy}
	page, err := tr.ReadBefore(-1, 50)
	if err != nil {
		t.Fatal(err)
	}
	var gotThinking, gotAssistant, gotToolCmd, gotToolResult string
	for _, it := range page.Items {
		switch it.ID {
		case "agy:1:thinking":
			gotThinking = it.Text
		case "agy:1":
			gotAssistant = it.Text
		case "agy:1:0":
			if it.Tool != nil {
				gotToolCmd = it.Tool.Command()
				gotToolResult, _ = it.Tool.vals["result"].(string)
			}
		}
	}
	if gotAssistant != fullContent {
		t.Fatalf("assistant content stayed truncated: len=%d containsMarker=%v", len(gotAssistant), strings.Contains(gotAssistant, "<truncated"))
	}
	if strings.Contains(gotThinking, "<truncated") || !strings.Contains(gotThinking, "final thought") {
		t.Fatalf("thinking stayed truncated: %q", gotThinking)
	}
	if gotToolCmd != "echo full_command_value" {
		t.Fatalf("tool command = %q, want %q", gotToolCmd, "echo full_command_value")
	}
	if strings.Contains(gotToolResult, "<truncated") || !strings.Contains(gotToolResult, "TAIL_END") {
		t.Fatalf("tool result stayed truncated: %q", gotToolResult)
	}
}

func TestAgyFullCRLFAndLateMetadataKeys(t *testing.T) {
	dir := t.TempDir()
	compactPath := filepath.Join(dir, "transcript.jsonl")
	fullPath := filepath.Join(dir, "transcript_full.jsonl")

	fullContent := "HEAD_" + strings.Repeat("x", 900) + "_TAIL"
	compactLine := `{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-15T10:00:01Z","content":"HEAD_<truncated 800 bytes>_TAIL","truncated_fields":["content"]}`
	// Put content FIRST so step_index, type, and created_at all appear well past byte 512,
	// and use CRLF endings in both files.
	fullLine := `{"content":"` + fullContent + `","step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-15T10:00:01Z"}`

	if err := os.WriteFile(compactPath, []byte(compactLine+"\r\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(fullPath, []byte(fullLine+"\r\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	tr := Transcript{Path: compactPath, Format: Agy}
	page, err := tr.ReadBefore(-1, 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 1 || page.Items[0].Text != fullContent {
		t.Fatalf("expected full content after CRLF & late metadata, got %+v", page.Items)
	}
}

func TestAgyFullStepFallbackAndRewindSafety(t *testing.T) {
	dir := t.TempDir()
	compactPath := filepath.Join(dir, "transcript.jsonl")
	fullPath := filepath.Join(dir, "transcript_full.jsonl")

	fullMatch := "prefix-ok\n" + strings.Repeat("body ", 100) + "end"
	compactLines := []string{
		// Step 1: created_at format differs (.123Z vs Z) -> fallback should match via prefix.
		agyTestLine(t, map[string]any{
			"step_index": 1, "source": "MODEL", "type": "PLANNER_RESPONSE", "status": "DONE",
			"created_at": "2026-12-15T10:00:01.123Z",
			"content":    "prefix-ok\n<truncated 500 bytes>", "truncated_fields": []any{"content"},
		}),
		// Step 2: post-rewind step whose full copy hasn't been written yet; full file only has
		// an old pre-rewind step 2 with different content -> fallback MUST NOT substitute it.
		agyTestLine(t, map[string]any{
			"step_index": 2, "source": "MODEL", "type": "PLANNER_RESPONSE", "status": "DONE",
			"created_at": "2026-12-15T10:05:00Z",
			"content":    "new-branch\n<truncated 400 bytes>", "truncated_fields": []any{"content"},
		}),
	}
	fullLines := []string{
		agyTestLine(t, map[string]any{
			"step_index": 1, "source": "MODEL", "type": "PLANNER_RESPONSE", "status": "DONE",
			"created_at": "2026-12-15T10:00:01Z",
			"content":    fullMatch,
		}),
		agyTestLine(t, map[string]any{
			"step_index": 2, "source": "MODEL", "type": "PLANNER_RESPONSE", "status": "DONE",
			"created_at": "2026-12-15T09:00:00Z",
			"content":    "stale-pre-rewind-branch full text",
		}),
	}
	if err := os.WriteFile(compactPath, []byte(strings.Join(compactLines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(fullPath, []byte(strings.Join(fullLines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	tr := Transcript{Path: compactPath, Format: Agy}
	page, err := tr.ReadBefore(-1, 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 2 {
		t.Fatalf("got %d items, want 2", len(page.Items))
	}
	if page.Items[0].Text != fullMatch {
		t.Fatalf("step 1 fallback failed: got %q", page.Items[0].Text)
	}
	if page.Items[1].Text != "new-branch\n<truncated 400 bytes>" {
		t.Fatalf("step 2 wrongly matched stale pre-rewind full step: got %q", page.Items[1].Text)
	}
}

func TestAgyFullLateUpgradePending(t *testing.T) {
	dir := t.TempDir()
	compactPath := filepath.Join(dir, "transcript.jsonl")
	fullPath := filepath.Join(dir, "transcript_full.jsonl")

	fullAnswer := "alpha\n" + strings.Repeat("more text ", 100) + "omega"
	fullToolRes := "Created At: 2026-12-15T10:00:02Z\n\nfull-tool-stdout-value"

	compactLines := []string{
		agyTestLine(t, map[string]any{
			"step_index": 1, "source": "MODEL", "type": "PLANNER_RESPONSE", "status": "DONE",
			"created_at": "2026-12-15T10:00:01Z",
			"content":    "alpha\n<truncated 900 bytes>\nomega",
			"tool_calls": []any{map[string]any{
				"name": "run_command",
				"args": map[string]any{"CommandLine": `"ls"`},
			}},
		}),
		agyTestLine(t, map[string]any{
			"step_index": 2, "source": "MODEL", "type": "GENERIC", "status": "DONE",
			"created_at": "2026-12-15T10:00:02Z",
			"content":    "Created At: 2026-12-15T10:00:02Z\n\n<truncated 500 bytes>",
		}),
	}
	if err := os.WriteFile(compactPath, []byte(strings.Join(compactLines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	tr := Transcript{Path: compactPath, Format: Agy}
	tools := map[string]*Item{}
	// First read while transcript_full.jsonl does NOT exist yet -> returns compact items and records pending.
	items, end, err := tr.ReadFrom(0, tools)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 || !strings.Contains(items[0].Text, "<truncated") {
		t.Fatalf("initial ReadFrom unexpected: %+v", items)
	}
	pending := tr.AgyPendingIn(0, end)
	if len(pending) != 2 {
		t.Fatalf("expected 2 pending truncated steps, got %d", len(pending))
	}
	// Before transcript_full.jsonl appears, upgrade yields nothing and keeps pending.
	up0, rem0 := tr.AgyUpgradePending(pending, tools)
	if len(up0) != 0 || len(rem0) != 2 {
		t.Fatalf("before full exists: upgraded=%d remaining=%d", len(up0), len(rem0))
	}

	// Now transcript_full.jsonl arrives late.
	fullLines := []string{
		agyTestLine(t, map[string]any{
			"step_index": 1, "source": "MODEL", "type": "PLANNER_RESPONSE", "status": "DONE",
			"created_at": "2026-12-15T10:00:01Z",
			"content":    fullAnswer,
			"tool_calls": []any{map[string]any{
				"name": "run_command",
				"args": map[string]any{"CommandLine": `"ls"`},
			}},
		}),
		agyTestLine(t, map[string]any{
			"step_index": 2, "source": "MODEL", "type": "GENERIC", "status": "DONE",
			"created_at": "2026-12-15T10:00:02Z",
			"content":    fullToolRes,
		}),
	}
	if err := os.WriteFile(fullPath, []byte(strings.Join(fullLines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	up, rem := tr.AgyUpgradePending(rem0, tools)
	if len(rem) != 0 {
		t.Fatalf("expected 0 remaining pending steps, got %d", len(rem))
	}
	var gotAns, gotRes string
	var gotDone bool
	for _, it := range up {
		if it.ID == "agy:1" {
			gotAns = it.Text
		}
		if it.ID == "agy:1:0" && it.Tool != nil {
			gotRes, _ = it.Tool.vals["result"].(string)
			gotDone = it.Tool.Done()
		}
	}
	if gotAns != fullAnswer {
		t.Fatalf("upgraded answer = %q, want %q", gotAns, fullAnswer)
	}
	if !gotDone || gotRes != "full-tool-stdout-value" {
		t.Fatalf("upgraded tool item: done=%v result=%q", gotDone, gotRes)
	}
}

func TestAgyFullIndexInodeReplacement(t *testing.T) {
	dir := t.TempDir()
	compactPath := filepath.Join(dir, "transcript.jsonl")
	fullPath := filepath.Join(dir, "transcript_full.jsonl")

	compactLine := agyTestLine(t, map[string]any{
		"step_index": 1, "source": "MODEL", "type": "PLANNER_RESPONSE", "status": "DONE",
		"created_at": "2026-12-15T10:00:01Z",
		"content":    "head\n<truncated 100 bytes>", "truncated_fields": []any{"content"},
	})
	if err := os.WriteFile(compactPath, []byte(compactLine+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Initial full file has only step 0 (not step 1), indexing it at size N.
	pad := strings.Repeat("a", 200)
	if err := os.WriteFile(fullPath, []byte(agyTestLine(t, map[string]any{
		"step_index": 0, "source": "USER_EXPLICIT", "type": "USER_INPUT", "status": "DONE",
		"created_at": "2026-12-15T10:00:00Z", "content": pad,
	})+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	tr := Transcript{Path: compactPath, Format: Agy}
	p1, err := tr.ReadBefore(-1, 20)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(p1.Items[0].Text, "<truncated") {
		t.Fatalf("expected truncated before replacement, got %q", p1.Items[0].Text)
	}

	// Atomically replace transcript_full.jsonl via rename (new inode, larger size, step 1 at byte 0).
	tmpFull := fullPath + ".tmp"
	want := "head\n" + strings.Repeat("b", 400) + "\ntail"
	if err := os.WriteFile(tmpFull, []byte(agyTestLine(t, map[string]any{
		"step_index": 1, "source": "MODEL", "type": "PLANNER_RESPONSE", "status": "DONE",
		"created_at": "2026-12-15T10:00:01Z", "content": want,
	})+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(tmpFull, fullPath); err != nil {
		t.Fatal(err)
	}

	p2, err := tr.ReadBefore(-1, 20)
	if err != nil {
		t.Fatal(err)
	}
	if p2.Items[0].Text != want {
		t.Fatalf("after atomic rename replacement got %q, want %q", p2.Items[0].Text, want)
	}
}
