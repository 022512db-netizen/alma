package server

import (
	"os"
	"path/filepath"
	"testing"
)

// G240b (Discord: Ian): a park writes the startup marker again when Go ran
// the launch's startup steps, so the woken Node skips resetStuckGenerations
// for the turns Go runs; a launch whose steps were Node's writes nothing.
func TestG240bParkRewritesStartupMarker(t *testing.T) {
	data := t.TempDir()
	marker := filepath.Join(data, goStartupDoneFile)
	s := &Server{cfg: Config{DataDir: data}}
	s.parkCron()
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("marker written for a launch Node started up")
	}
	s.early.Store(true)
	s.parkCron()
	if _, err := os.Stat(marker); err != nil {
		t.Fatalf("no marker after the park: %v", err)
	}
	t.Setenv("ALMA_NODE_GEN_READY", "1")
	_ = os.Remove(marker)
	s.parkCron()
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("marker written with ready-in-Go off")
	}
}
