package recorder

import (
	"os"
	"path/filepath"
	"testing"
)

// A packaged helper is used only beside the very source it was built from
// (Discord: zevin_zh: a Mac without swiftc never read its screenshots).
func TestPrebuiltHelper(t *testing.T) {
	dir := t.TempDir()
	src := SwiftSources()["alma-ocr"]
	if got := prebuiltHelper(dir, "alma-ocr", src); got != "" {
		t.Fatalf("empty folder: %q", got)
	}
	bin := filepath.Join(dir, "alma-ocr")
	os.WriteFile(bin, []byte("bin"), 0o755)
	if got := prebuiltHelper(dir, "alma-ocr", src); got != "" {
		t.Fatalf("binary without its source: %q", got)
	}
	os.WriteFile(bin+".swift", []byte(src+"// older\n"), 0o644)
	if got := prebuiltHelper(dir, "alma-ocr", src); got != "" {
		t.Fatalf("another source: %q", got)
	}
	os.WriteFile(bin+".swift", []byte(src), 0o644)
	if got := prebuiltHelper(dir, "alma-ocr", src); got != bin {
		t.Fatalf("matching source: %q, want %q", got, bin)
	}
	if got := prebuiltHelper("", "alma-ocr", src); got != "" {
		t.Fatalf("no folder: %q", got)
	}
	r := &Recorder{opt: Options{PrebuiltDir: dir}}
	if got, err := r.compileSwift("alma-ocr", src); err != nil || got != bin {
		t.Fatalf("compileSwift: %q, %v (swiftc must not run)", got, err)
	}
}
