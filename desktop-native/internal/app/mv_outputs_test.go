package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/yetone/alma/desktop-native/internal/api"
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

// Discord: Lifesign — moving a project thread to Uncategorized transfers the
// thread's generated outputs to the uncategorized date folder's outputs/ (never
// touching git repo source files outside outputs/) and leaves links behind.
func TestMvThreadOutputsToUncategorized(t *testing.T) {
	root := t.TempDir()
	proj := filepath.Join(root, "proj")
	dst := filepath.Join(root, "2026-12-15", "chat-1", "outputs")
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.MkdirAll(filepath.Join(proj, "outputs", "charts"), 0o755))
	must(os.MkdirAll(filepath.Join(proj, ".git"), 0o755))
	outFile := filepath.Join(proj, "outputs", "charts", "summary.md")
	srcFile := filepath.Join(proj, "main.go")
	must(os.WriteFile(outFile, []byte("# summary"), 0o644))
	must(os.WriteFile(srcFile, []byte("package main"), 0o644))

	msgs := []api.Message{{
		ID: "m1",
		Message: api.UIMessage{
			Role: "assistant",
			Parts: []api.Part{
				{Type: "tool-Write", State: "output-available", Input: json.RawMessage(`{"file_path":"outputs/charts/summary.md"}`)},
				{Type: "tool-Write", State: "output-available", Input: json.RawMessage(`{"file_path":"main.go"}`)},
			},
		},
	}}

	// In a git repo, only outputs/ deliverables are moved; repo source stays untouched.
	files := mvThreadOutputFiles(proj, msgs)
	if len(files) != 1 || filepath.Clean(files[0]) != filepath.Clean(outFile) {
		t.Fatalf("git repo files = %v, want [%s]", files, outFile)
	}
	if n := mvMoveFileList(proj, files, dst); n != 1 {
		t.Fatalf("moved = %d, want 1", n)
	}
	moved := filepath.Join(dst, "charts", "summary.md")
	if b, err := os.ReadFile(moved); err != nil || string(b) != "# summary" {
		t.Fatalf("moved file = %q, err=%v", b, err)
	}
	if b, err := os.ReadFile(outFile); err != nil || string(b) != "# summary" {
		t.Fatalf("old path should still resolve via link: %q, err=%v", b, err)
	}
	if fi, err := os.Lstat(srcFile); err != nil || fi.Mode()&os.ModeSymlink != 0 {
		t.Fatalf("git source file should stay untouched: %v, err=%v", fi, err)
	}

	// In a non-git folder, Write deliverables outside outputs/ also move to outputs/.
	notes := filepath.Join(root, "notes")
	must(os.MkdirAll(notes, 0o755))
	doc := filepath.Join(notes, "brief.md")
	must(os.WriteFile(doc, []byte("brief"), 0o644))
	nmsgs := []api.Message{{
		ID: "m2",
		Message: api.UIMessage{
			Role:  "assistant",
			Parts: []api.Part{{Type: "tool-Write", State: "output-available", Input: json.RawMessage(`{"file_path":"brief.md"}`)}},
		},
	}}
	nfiles := mvThreadOutputFiles(notes, nmsgs)
	if len(nfiles) != 1 || filepath.Clean(nfiles[0]) != filepath.Clean(doc) {
		t.Fatalf("non-git files = %v, want [%s]", nfiles, doc)
	}
	if n := mvMoveFileList(notes, nfiles, dst); n != 1 {
		t.Fatalf("non-git moved = %d, want 1", n)
	}
	if b, err := os.ReadFile(filepath.Join(dst, "brief.md")); err != nil || string(b) != "brief" {
		t.Fatalf("non-git moved doc = %q, err=%v", b, err)
	}
}
