package main

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// TestPtyHelpersExecutable: node-pty's npm tarball ships spawn-helper
// without its exec bit; staging gives it one.
func TestPtyHelpersExecutable(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no exec bit on Windows")
	}
	nm := t.TempDir()
	var files []string
	for _, rel := range []string{"node-pty/prebuilds/darwin-arm64/spawn-helper", "node-pty/prebuilds/darwin-x64/spawn-helper", "node-pty/build/Release/spawn-helper"} {
		f := filepath.Join(nm, rel)
		if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		files = append(files, f)
	}
	if err := ptyHelpersExecutable(nm); err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		st, err := os.Stat(f)
		if err != nil {
			t.Fatal(err)
		}
		if st.Mode()&0o111 == 0 {
			t.Errorf("%s is %v", f, st.Mode())
		}
	}
	if err := ptyHelpersExecutable(t.TempDir()); err != nil {
		t.Errorf("no node-pty: %v", err)
	}
}
