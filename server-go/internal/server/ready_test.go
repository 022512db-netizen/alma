package server

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// G18d: the launch marker for Node and early serving follow the startup
// steps' outcome and the kill switch.
func TestMarkStartupDone(t *testing.T) {
	for _, tc := range []struct {
		name    string
		allDone bool
		env     string
		early   bool
	}{
		{"all done", true, "", true},
		{"a step left to Node", false, "", false},
		{"ready kill switch", true, "ALMA_NODE_GEN_READY", false},
		{"owner kill switch", true, "ALMA_NODE_GEN_OWNER", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.env != "" {
				t.Setenv(tc.env, "1")
			}
			dir := t.TempDir()
			marker := filepath.Join(dir, goStartupDoneFile)
			if err := os.WriteFile(marker, []byte("stale"), 0o600); err != nil {
				t.Fatal(err)
			}
			s := &Server{cfg: Config{DataDir: dir}}
			s.markStartupDone(tc.allDone)
			if s.early.Load() != tc.early {
				t.Fatalf("early = %v, want %v", s.early.Load(), tc.early)
			}
			_, err := os.Stat(marker)
			if (err == nil) != tc.early {
				t.Fatalf("marker present = %v, want %v", err == nil, tc.early)
			}
			if tc.early {
				ctx, cancel := context.WithCancel(context.Background())
				cancel() // goReady must not wait at all
				if err := s.goReady(ctx); err != nil {
					t.Fatalf("goReady = %v", err)
				}
			}
		})
	}
}
