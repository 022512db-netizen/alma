package server

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestActiveSwarm(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC)
	write := func(id, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Join(dir, id), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, id, "swarm.json"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if activeSwarm(filepath.Join(dir, "missing"), now) {
		t.Fatal("no folder: no swarm")
	}
	write("sw_done", `{"updatedAt":"2026-11-25T11:59:00.000Z","done":{"seq":3}}`)
	write("sw_old", `{"updatedAt":"2026-11-20T11:59:00.000Z"}`)
	write("notaswarm", `{"updatedAt":"2026-11-25T11:59:00.000Z"}`)
	write("sw_torn", `{"updatedAt":`)
	if activeSwarm(dir, now) {
		t.Fatal("done, stale, foreign and torn swarms are not active")
	}
	write("sw_live", `{"updatedAt":"2026-11-25T11:00:00.000Z","done":null}`)
	if !activeSwarm(dir, now) {
		t.Fatal("a recent swarm not done is active")
	}
}
