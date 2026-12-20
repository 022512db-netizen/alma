package herdrtranscript

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// A kept listing never hides a transcript written after it was taken:
// the folder's mtime moves, or it changed too lately to be kept.
func TestDirCacheSeesNewTranscripts(t *testing.T) {
	home := t.TempDir()
	old := time.Now().Add(-time.Hour)
	day := filepath.Join(home, ".codex", "sessions", "2026", "12", "20")
	pi := filepath.Join(home, ".pi", "agent", "sessions", "--code-x--")
	for _, d := range []string{day, pi} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	age := func(stamp time.Time, paths ...string) {
		for _, p := range paths {
			if err := os.Chtimes(p, stamp, stamp); err != nil {
				t.Fatal(err)
			}
		}
	}
	write := func(p string) {
		if err := os.WriteFile(p, []byte("{}\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	codexID := "0193a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a5b"
	piID := "0193a1b2-c3d4-7e5f-8a9b-aaaaaaaaaaaa"
	homes := []string{filepath.Join(home, ".codex")}
	age(old, day, pi)
	if got := FindCodexTranscript(codexID, homes); got != "" {
		t.Fatalf("codex before = %q", got)
	}
	if got := FindPiTranscript("id", piID, home); got != "" {
		t.Fatalf("pi before = %q", got)
	}

	// Written just now: the folder changed too lately to be kept.
	rollout := filepath.Join(day, "rollout-2026-12-20T01-02-03-"+codexID+".jsonl")
	write(rollout)
	session := filepath.Join(pi, "2026-12-20T01-02-03-000Z_"+piID+".jsonl")
	write(session)
	if got := FindCodexTranscript(codexID, homes); got != rollout {
		t.Fatalf("codex fresh = %q", got)
	}
	if got := FindPiTranscript("id", piID, home); got != session {
		t.Fatalf("pi fresh = %q", got)
	}

	// Kept once old; a second rollout moves the folder's mtime again.
	age(old.Add(time.Minute), day, pi, rollout)
	if got := FindCodexTranscript(codexID, homes); got != rollout {
		t.Fatalf("codex kept = %q", got)
	}
	newer := filepath.Join(day, "rollout-2026-12-20T05-06-07-"+codexID+".jsonl")
	write(newer)
	age(old.Add(2*time.Minute), day, newer)
	if got := FindCodexTranscript(codexID, homes); got != newer {
		t.Fatalf("codex newer = %q", got)
	}

	// A pi session found once and then moved: found where it went.
	if got := FindPiTranscript("id", piID, home); got != session {
		t.Fatalf("pi known = %q", got)
	}
	moved := filepath.Join(filepath.Dir(pi), "--code-y--", filepath.Base(session))
	if err := os.MkdirAll(filepath.Dir(moved), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(session, moved); err != nil {
		t.Fatal(err)
	}
	if got := FindPiTranscript("id", piID, home); got != moved {
		t.Fatalf("pi moved = %q", got)
	}
	if err := os.Remove(moved); err != nil {
		t.Fatal(err)
	}
	if got := FindPiTranscript("id", piID, home); got != "" {
		t.Fatalf("pi removed = %q", got)
	}

	// Removed: gone from the answer too.
	if err := os.Remove(newer); err != nil {
		t.Fatal(err)
	}
	age(old.Add(3*time.Minute), day)
	if got := FindCodexTranscript(codexID, homes); got != rollout {
		t.Fatalf("codex after remove = %q", got)
	}
}
