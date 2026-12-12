package server

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/alma/server-go/internal/tasks"
)

// G431: run-status's "tasks" hand-off says which.
func TestG431RunStatusTasksWhy(t *testing.T) {
	p := filepath.Join(t.TempDir(), "tasks.json")
	old := idleTaskFile
	idleTaskFile = func() (string, error) { return p, nil }
	t.Cleanup(func() { idleTaskFile = old })
	s := &Server{}
	for body, want := range map[string]string{
		`[{"id":"a","parentThreadId":"t1","runInBackground":true,"status":"running"}]`: "a cut-off task",
		`{`:                                 "tasks file not JSON",
		`[7]`:                               "task record not an object",
		`[]`:                                "",
		`[{"id":"c","status":"completed"}]`: "",
	} {
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, why := s.runStatusTasksWhy("t1"); why != want {
			t.Errorf("%s: why %q, want %q", body, why, want)
		}
	}
	s.taskMirror = &tasks.Mirror{}
	if !s.taskMirror.Seed([]tasks.Record{{ID: "g", Text: `{"id":"g"}`, ListText: `{"id":"g"}`}}) {
		t.Fatal("seed")
	}
	if _, why := s.runStatusTasksWhy("t1"); why != "" {
		t.Errorf("mirror: %q", why)
	}
	t.Setenv("ALMA_NODE_GEN_LAZY_AGENTS", "1")
	if _, why := s.runStatusTasksWhy("t1"); why != "switched off" {
		t.Errorf("switched off: %q", why)
	}
}
