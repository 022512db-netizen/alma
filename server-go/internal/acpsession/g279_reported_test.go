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

// TestG279c2ReportedWindows: getReportedContextWindow over the file — the
// plausible entries only, nothing for a missing file.
func TestG279c2ReportedWindows(t *testing.T) {
	dir := t.TempDir()
	if w, ok := ReportedWindows(dir)("a:x"); ok || w != 0 {
		t.Fatal("no file")
	}
	if err := os.WriteFile(filepath.Join(dir, ReportedWindowsFile), []byte(`{"a:x":{"window":200000},"bad":{"window":5},"s":{"window":"9000"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	r := ReportedWindows(dir)
	if w, ok := r("a:x"); !ok || w != 200000 {
		t.Fatalf("a:x = %d %v", w, ok)
	}
	for _, k := range []string{"bad", "s", "none"} {
		if _, ok := r(k); ok {
			t.Fatalf("%s reported", k)
		}
	}
	in := ContextWindowInput{ProviderID: "a", ModelID: "x", Declared: 100000}
	if w, _ := ResolveContextWindow(in, r); w != 200000 {
		t.Fatalf("reported over declared: %d", w)
	}
	in.UserOverride = 50000
	if w, _ := ResolveContextWindow(in, r); w != 50000 {
		t.Fatalf("override: %d", w)
	}
}
