//go:build windows

package acpsession

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// A .cmd wrapper under a folder with a space (npx.cmd in C:\Program
// Files\nodejs) runs, its arguments intact. Without call, cmd /s stripped
// the quotes around the wrapper and ran `...\Program` (Discord: wankeycheng).
func TestCmdWrapperUnderAPathWithASpaceRuns(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "Program Files", "nodejs")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	wrapper := filepath.Join(dir, "npx.cmd")
	if err := os.WriteFile(wrapper, []byte("@echo off\r\necho ran %*\r\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	sc := Host{GOOS: "windows", Getenv: os.Getenv}.ResolveSpawnable(wrapper, []string{"-y", "@zed-industries/claude-code-acp@latest", "with space"})
	out, err := exec.Command(sc.Command, sc.Args...).CombinedOutput()
	if got, want := strings.TrimSpace(string(out)), `ran -y @zed-industries/claude-code-acp@latest "with space"`; err != nil || got != want {
		t.Fatalf("%v %v: %q (%v), want %q", sc.Command, sc.Args, got, err, want)
	}
}
