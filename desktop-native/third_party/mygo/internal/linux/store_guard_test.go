//go:build linux && (amd64 || arm64)

package linux

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// alma-releases#548: a run that died inside a store's open leaves the
// marker behind, and the next run refuses stores instead of aborting again.
func TestStoreGuardRefusesAfterAbort(t *testing.T) {
	dir := t.TempDir()
	now := time.Unix(1_800_000_000, 0)
	g := storeGuard{path: filepath.Join(dir, storeGuardName), now: func() time.Time { return now }}

	if err := g.enter(); err != nil {
		t.Fatalf("first open refused: %v", err)
	}
	g.leave()
	if _, err := os.Stat(g.path); !os.IsNotExist(err) {
		t.Fatalf("marker left after a good open: %v", err)
	}
	if err := g.enter(); err != nil {
		t.Fatalf("open after a good one refused: %v", err)
	}
	g.leave()

	// Another process (the run that aborted) left its marker.
	if err := os.WriteFile(g.path, []byte("1800000000 1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	now = now.Add(time.Hour)
	err := g.enter()
	if err == nil || !strings.Contains(err.Error(), "aborted") {
		t.Fatalf("open after an abort: %v, want refused", err)
	}
	// Still refused: refusing writes no marker of its own.
	if err := g.enter(); err == nil {
		t.Fatal("second open after an abort was let through")
	}

	// After the hold, one more try.
	now = now.Add(storeGuardHold)
	if err := g.enter(); err != nil {
		t.Fatalf("open after the hold refused: %v", err)
	}
	g.leave()
}

func TestStoreGuardOwnMarkerIsNoCrash(t *testing.T) {
	dir := t.TempDir()
	g := newStoreGuard(dir)
	if err := g.enter(); err != nil {
		t.Fatal(err)
	}
	// A second open in the same run before the first left (or after a
	// panic in it) is not a crash of an earlier run.
	if err := g.enter(); err != nil {
		t.Fatalf("own marker refused: %v", err)
	}
	g.leave()
}

func TestStoreGuardGarbageMarkerRefuses(t *testing.T) {
	dir := t.TempDir()
	g := newStoreGuard(dir)
	if err := os.WriteFile(g.path, []byte(""), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := g.enter(); err == nil {
		t.Fatal("an unreadable marker (a crash mid-write) was let through")
	}
}
