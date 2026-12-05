//go:build darwin

package fswatch

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func openFDs(t *testing.T) int {
	t.Helper()
	ents, err := os.ReadDir("/dev/fd")
	if err != nil {
		t.Fatal(err)
	}
	return len(ents)
}

// A workspace of 3000 files holds a descriptor per folder and at most
// darwinHotFiles for files, not one per file, and a write to a file without
// one is still seen (Discord: INNOKSADK).
func TestDarwinTreeFewDescriptors(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for d := range 10 {
		dir := filepath.Join(root, fmt.Sprintf("d%d", d))
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		for f := range 300 {
			if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("f%03d.txt", f)), []byte("x"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	before := openFDs(t)
	events := make(chan [2]string, 64)
	w, err := WatchTree(root, func(typ, name string) { events <- [2]string{typ, name} }, func(error) {})
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	if held := openFDs(t) - before; held > 11+darwinHotFiles+3 {
		t.Fatalf("%d descriptors held for 11 folders and 3000 files", held)
	}
	if err := os.WriteFile(filepath.Join(root, "d3", "f150.txt"), []byte("changed"), 0o644); err != nil {
		t.Fatal(err)
	}
	deadline := time.After(darwinPoll + 5*time.Second)
	for {
		select {
		case ev := <-events:
			if ev == [2]string{EventChange, "d3/f150.txt"} {
				return
			}
		case <-deadline:
			t.Fatal("no change for a file without a descriptor")
		}
	}
}
