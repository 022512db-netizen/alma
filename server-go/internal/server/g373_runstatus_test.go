package server

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/alma/server-go/internal/tasks"
)

// G373: run-status counts a background subagent Go runs from Go's copy of
// the task records instead of deferring on tasks.json's running record.
func TestG373RunStatusTasks(t *testing.T) {
	p := filepath.Join(t.TempDir(), "tasks.json")
	old := idleTaskFile
	idleTaskFile = func() (string, error) { return p, nil }
	t.Cleanup(func() { idleTaskFile = old })
	const live = `{"id":"g","parentThreadId":"t1","runInBackground":true,"status":"running"}`
	if err := os.WriteFile(p, []byte(`[`+live+`]`), 0o644); err != nil {
		t.Fatal(err)
	}

	s := &Server{}
	if _, ok := s.runStatusTasks("t1"); ok {
		t.Fatal("no copy yet: tasks.json's running record is Node's to settle")
	}

	s.taskMirror = &tasks.Mirror{}
	rec := func(id, text string) tasks.Record { return tasks.Record{ID: id, Text: text, ListText: text} }
	if !s.taskMirror.Seed([]tasks.Record{
		rec("g", live),
		rec("z", `{"id":"z","parentThreadId":"t1","runInBackground":true,"status":"running"}`),
		rec("f", `{"id":"f","parentThreadId":"t1","runInBackground":false,"status":"running"}`),
		rec("o", `{"id":"o","parentThreadId":"t2","runInBackground":true,"status":"running"}`),
		rec("c", `{"id":"c","parentThreadId":"t1","runInBackground":true,"status":"completed"}`),
	}) {
		t.Fatal("seed")
	}
	s.taskMirror.Own("g", true)
	s.taskMirror.Own("f", true)
	s.taskMirror.Own("o", true)
	s.taskMirror.Own("c", true)
	if n, ok := s.runStatusTasks("t1"); !ok || n != 1 {
		t.Fatalf("t1: %d %v, want 1 (g: Go runs it; z: nothing behind it)", n, ok)
	}
	if n, ok := s.runStatusTasks("t3"); !ok || n != 0 {
		t.Fatalf("t3: %d %v", n, ok)
	}

	t.Setenv("ALMA_NODE_RUNSTATUS_MIRROR", "1")
	if _, ok := s.runStatusTasks("t1"); ok {
		t.Fatal("kill switch: tasks.json alone")
	}
}
