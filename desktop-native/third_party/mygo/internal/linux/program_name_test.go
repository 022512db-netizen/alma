//go:build linux && (amd64 || arm64)

package linux

import (
	"os"
	"path/filepath"
	"testing"
)

func TestProgramNameFollowsTheExecutableNotTheImage(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "alma")
	if err := os.WriteFile(exe, nil, 0o755); err != nil {
		t.Fatal(err)
	}
	run := filepath.Join(dir, "AppRun")
	if err := os.Symlink(exe, run); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{exe, run} {
		if got := executableName(p); got != "alma" {
			t.Errorf("executableName(%q) = %q, want alma", p, got)
		}
	}
}
