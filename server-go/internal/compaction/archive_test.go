package compaction

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

func TestArchiveBlockRoundTrip(t *testing.T) {
	refs := []ArchiveRef{{Path: "/a/0001.md", MessageCount: 4}, {Path: "/a/0002.md", MessageCount: 1}, {Path: "/a/0001.md", MessageCount: 9}}
	s := WithArchiveBlock("## summary\n\n"+RenderArchiveBlock(refs[:1]), refs)
	if !strings.HasPrefix(s, "## summary\n\n<compaction_archives>\n") || strings.Count(s, "<compaction_archives>") != 1 {
		t.Fatalf("block: %q", s)
	}
	if !strings.Contains(s, "(2 files, oldest first; each covers one compaction)") ||
		!strings.Contains(s, "- `/a/0002.md` (1 messages) — latest") || !strings.Contains(s, "Start with `/a/0002.md`.") {
		t.Fatalf("block: %q", s)
	}
	got, ok := ParseArchiveRefs(s)
	if !ok || len(got) != 2 || got[0] != refs[0] || got[1] != refs[1] {
		t.Fatalf("parsed %v %v", got, ok)
	}
	if StripArchiveBlocks(s) != "## summary" {
		t.Fatalf("strip: %q", StripArchiveBlocks(s))
	}
	if WithArchiveBlock("x", nil) != "x" || WithArchiveBlock("", refs[:1]) != RenderArchiveBlock(refs[:1]) {
		t.Fatal("empty sides")
	}
	// A line separator Go's multiline mode does not split on: Node parses.
	if _, ok := ParseArchiveRefs("<compaction_archives> </compaction_archives>"); ok {
		t.Fatal("U+2028 parsed in Go")
	}
}

func TestWriteArchiveSequence(t *testing.T) {
	root := t.TempDir()
	msgs, err := jsonx.Parse([]byte(`[{"role":"user","content":"hello"}]`))
	if err != nil {
		t.Fatal(err)
	}
	body, err := RenderModelArchive(msgs.([]any))
	if err != nil || body == nil {
		t.Fatalf("render: %v %v", body, err)
	}
	first := WriteArchive(root, "t/1", body, nil)
	second := WriteArchive(root, "t/1", body, []ArchiveRef{*first})
	if first == nil || second == nil || first.MessageCount != 1 {
		t.Fatalf("refs %v %v", first, second)
	}
	if filepath.Dir(first.Path) != filepath.Dir(second.Path) || !strings.HasPrefix(filepath.Base(first.Path), "0001-") ||
		!strings.HasPrefix(filepath.Base(second.Path), "0002-") {
		t.Fatalf("paths %s %s", first.Path, second.Path)
	}
	b, err := os.ReadFile(second.Path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "# Compaction archive #2") || !strings.Contains(string(b), "Earlier compactions of this thread are archived in:\n- `"+first.Path+"` (1 messages)") ||
		!strings.Contains(string(b), "hello") {
		t.Fatalf("archive: %s", b)
	}
	if ISOTime(time.Date(2026, 1, 2, 3, 4, 5, 6e6, time.UTC)) != "2026-01-02T03:04:05.006Z" {
		t.Fatal("ISOTime")
	}
}
