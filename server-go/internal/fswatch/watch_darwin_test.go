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

// Files without a descriptor are stat'ed when FSEvents names them, not all
// of them every darwinPoll: on an external drive each stat is a TCC check,
// and a workspace there kept tccd busy (Discord: Ray).
func TestDarwinTreeColdFilesByFSEvents(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for f := range 300 {
		if err := os.WriteFile(filepath.Join(root, fmt.Sprintf("f%03d.txt", f)), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	events := make(chan [2]string, 64)
	w, err := WatchTree(root, func(typ, name string) { events <- [2]string{typ, name} }, func(error) {})
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	tree := w.(*darwinTree)
	if tree.fse == nil {
		t.Fatal("no FSEvents stream")
	}
	time.Sleep(darwinPoll + darwinPoll/2)
	if err := os.WriteFile(filepath.Join(root, "f150.txt"), []byte("changed"), 0o644); err != nil {
		t.Fatal(err)
	}
	deadline := time.After(10 * time.Second)
	for {
		select {
		case ev := <-events:
			if ev == [2]string{EventChange, "f150.txt"} {
				if n := tree.polls.Load(); n != 0 {
					t.Fatalf("every file was stat'ed %d times", n)
				}
				return
			}
		case <-deadline:
			t.Fatal("no change for a file without a descriptor")
		}
	}
}
