package acpsession

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestG279ReportedWindowFile: recordReportedContextWindow on the file —
// implausible reports and entries dropped, the latest report kept in its
// place, no write when it already says so.
func TestG279ReportedWindowFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ReportedWindowsFile)
	if err := os.WriteFile(path, []byte(`{"a:x":{"window":128000,"updatedAt":1},"bad":{"window":5},"b:y":{"window":64000,"updatedAt":2}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	now := time.UnixMilli(1700000000000)
	if err := RecordReportedWindowFile(dir, "a:x", 200000.7, now); err != nil {
		t.Fatal(err)
	}
	want := "{\n  \"a:x\": {\n    \"window\": 200000,\n    \"updatedAt\": 1700000000000\n  },\n  \"b:y\": {\n    \"window\": 64000,\n    \"updatedAt\": 2\n  }\n}"
	b, _ := os.ReadFile(path)
	if string(b) != want {
		t.Fatalf("got\n%s\nwant\n%s", b, want)
	}
	// Same window: untouched; implausible: ignored.
	if err := RecordReportedWindowFile(dir, "a:x", 200000, now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := RecordReportedWindowFile(dir, "c:z", 10, now); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); string(b) != want {
		t.Fatalf("rewritten\n%s", b)
	}
}
