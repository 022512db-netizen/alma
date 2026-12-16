package herdrtranscript

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestParseCodexStripsMemCitations(t *testing.T) {
	citation := "<oai-mem-citation>\n<citation_entries>\nMEMORY.md:128-128|note=[isolated Snellius source staging guidance]\n</citation_entries>\n<rollout_ids>\n01a22e7b-25a6-7b42-8aa5-47b5d6d4dcfb\n</rollout_ids>\n</oai-mem-citation>"

	type line struct {
		Timestamp string `json:"timestamp"`
		Type      string `json:"type"`
		Payload   any    `json:"payload"`
	}
	msg := func(id, text string) line {
		return line{
			Timestamp: "2026-12-16T03:49:00Z",
			Type:      "response_item",
			Payload: map[string]any{
				"type":    "message",
				"id":      id,
				"role":    "assistant",
				"content": []map[string]any{{"type": "output_text", "text": text}},
			},
		}
	}

	records := []line{
		{Timestamp: "2026-12-16T03:48:00Z", Type: "session_meta", Payload: map[string]any{"id": "abc"}},
		msg("a1", "Report written; ready.\n\n"+citation),
		msg("a2", "  "+citation+"\n"),
		msg("a3", "First part.\n"+citation+"\nSecond part.\n"+citation),
		msg("a4", "Codex uses `<oai-mem-citation>` for memory."),
	}

	dir := t.TempDir()
	file := filepath.Join(dir, "rollout.jsonl")
	var buf []byte
	for _, r := range records {
		b, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		buf = append(buf, b...)
		buf = append(buf, '\n')
	}
	if err := os.WriteFile(file, buf, 0o644); err != nil {
		t.Fatal(err)
	}

	tr := &Transcript{Path: file, Format: Codex}
	page, err := tr.ReadBefore(-1, 50)
	if err != nil {
		t.Fatal(err)
	}

	want := [][2]string{
		{"a1", "Report written; ready."},
		{"a3", "First part.\n\nSecond part."},
		{"a4", "Codex uses `<oai-mem-citation>` for memory."},
	}
	if len(page.Items) != len(want) {
		t.Fatalf("got %d items (%+v), want %d", len(page.Items), page.Items, len(want))
	}
	for i, w := range want {
		got := page.Items[i]
		if got.Kind != "assistant" || got.ID != w[0] || got.Text != w[1] {
			t.Errorf("item[%d] = (%s, %s, %q), want (assistant, %s, %q)", i, got.Kind, got.ID, got.Text, w[0], w[1])
		}
	}
}
