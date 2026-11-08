package app

import (
	"os"
	"path/filepath"
	"testing"
)

// TestHandoffPageInBundle finds connected.html where almapack stages it
// (cmd/almapack/stage_connected.go: <resources>/renderer): the macOS
// bundle's Contents/Resources, resources/ next to the Windows and Linux
// executables.
func TestHandoffPageInBundle(t *testing.T) {
	for _, c := range []struct{ name, exe, page string }{
		{"macos", "Alma.app/Contents/MacOS/Alma", "Alma.app/Contents/Resources/renderer"},
		{"windows", "Alma/Alma.exe", "Alma/resources/renderer"},
		{"linux", "alma/alma", "alma/resources/renderer"},
	} {
		t.Run(c.name, func(t *testing.T) {
			root := t.TempDir()
			exe := filepath.Join(root, filepath.FromSlash(c.exe))
			if got := HandoffPageInBundle(exe); got != "" {
				t.Fatalf("empty bundle: %q", got)
			}
			page := filepath.Join(root, filepath.FromSlash(c.page))
			if err := os.MkdirAll(page, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(page, "connected.html"), []byte("<title>x</title>"), 0o644); err != nil {
				t.Fatal(err)
			}
			got := HandoffPageInBundle(exe)
			if got == "" || filepath.Clean(got) != filepath.Clean(page) {
				t.Errorf("HandoffPageInBundle = %q, want %q", got, page)
			}
		})
	}
}
