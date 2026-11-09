//go:build !windows

package sidecar

import (
	"os"
	"testing"
)

// The Linux package updater relaunches the app from a work dir it then
// removes; the server must not start in that dir (Discord: 3wann).
func TestWorkDirAfterCwdRemoved(t *testing.T) {
	wd, _ := os.Getwd()
	t.Cleanup(func() { os.Chdir(wd) })
	if got := workDir(); got != "" {
		t.Fatalf("workDir with a live cwd = %q, want \"\"", got)
	}
	gone, err := os.MkdirTemp("", "alma-cwd-")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(gone); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(gone); err != nil {
		t.Fatal(err)
	}
	got := workDir()
	if got == "" {
		t.Fatal("workDir kept the removed cwd")
	}
	if st, err := os.Stat(got); err != nil || !st.IsDir() {
		t.Fatalf("workDir = %q, not an existing dir", got)
	}
	if cmd := command(&Launch{Name: "true"}, 1, Options{}); cmd.Dir != got {
		t.Fatalf("command Dir = %q, want %q", cmd.Dir, got)
	}
}
