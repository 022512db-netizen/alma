package app

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestMvMoveOutputs(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(root, "session", "outputs")
	dst := filepath.Join(root, "proj", "outputs")
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.MkdirAll(filepath.Join(src, "site"), 0o755))
	must(os.WriteFile(filepath.Join(src, "report.md"), []byte("new"), 0o644))
	must(os.WriteFile(filepath.Join(src, "site", "index.html"), []byte("x"), 0o644))
	must(os.WriteFile(filepath.Join(src, ".DS_Store"), nil, 0o644))
	must(os.MkdirAll(dst, 0o755))
	must(os.WriteFile(filepath.Join(dst, "report.md"), []byte("old"), 0o644))

	if n := mvMoveOutputs(src, dst); n != 2 {
		t.Fatalf("moved %d, want 2", n)
	}
	if b, _ := os.ReadFile(filepath.Join(dst, "report.md")); string(b) != "old" {
		t.Fatalf("the project's own report.md changed: %q", b)
	}
	if b, _ := os.ReadFile(filepath.Join(dst, "report 2.md")); string(b) != "new" {
		t.Fatalf("report 2.md = %q", b)
	}
	if _, err := os.Stat(filepath.Join(dst, "site", "index.html")); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		// The old path still opens the file.
		if b, _ := os.ReadFile(filepath.Join(src, "report.md")); string(b) != "new" {
			t.Fatalf("old path reads %q", b)
		}
	}
	// A second move finds only links and moves nothing.
	if n := mvMoveOutputs(src, dst); n != 0 {
		t.Fatalf("second move moved %d", n)
	}
	if n := mvMoveOutputs(filepath.Join(root, "none"), dst); n != 0 {
		t.Fatal("a missing folder moves nothing")
	}
}
