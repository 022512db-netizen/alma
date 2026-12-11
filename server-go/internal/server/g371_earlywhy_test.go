package server

import (
	"context"
	"testing"
)

// G371: a launch whose startup steps stay Node's says which step or which
// switch in its boot wake, a fixed phrase of the code.
func TestG371EarlyWhy(t *testing.T) {
	s := &Server{cfg: Config{DataDir: t.TempDir()}}
	s.markStartupDone(false)
	if s.earlyWhy != "" {
		t.Errorf("a step left sets its own why: %q", s.earlyWhy)
	}
	t.Setenv("ALMA_NODE_GEN_READY", "1")
	s.markStartupDone(true)
	if s.earlyWhy != "ready off" || s.early.Load() {
		t.Errorf("ready switch: %q %v", s.earlyWhy, s.early.Load())
	}

	t.Setenv("ALMA_NODE_GEN_SCHEMA", "1")
	s = &Server{cfg: Config{DataDir: t.TempDir()}}
	s.migrateSchema(context.Background())
	if s.earlyWhy != "schema off" || s.early.Load() {
		t.Errorf("schema switch: %q", s.earlyWhy)
	}
}
