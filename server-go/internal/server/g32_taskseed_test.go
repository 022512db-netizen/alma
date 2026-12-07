package server

import (
	"testing"

	"github.com/yetone/alma/server-go/internal/tasks"
)

func TestG32SeedRecords(t *testing.T) {
	g29TaskFile(t, `[{"id":"a","status":"completed","messages":[{"role":"user"}]},{"id":"b","status":"failed"}]`)
	recs, ok := loadIdleTasks()
	if !ok {
		t.Fatal("load")
	}
	m := &tasks.Mirror{}
	seed := make([]tasks.Record, len(recs))
	for i, r := range recs {
		seed[i] = tasks.Record{ID: r.id, Text: r.text, ListText: r.listText}
	}
	m.Seed(seed)
	if got := m.List(); got != `[{"id":"a","status":"completed"},{"id":"b","status":"failed"}]` {
		t.Fatalf("list %s", got)
	}
	if txt, _ := m.Get("a"); txt != `{"id":"a","status":"completed","messages":[{"role":"user"}]}` {
		t.Fatalf("get %s", txt)
	}
	s := &Server{taskMirror: m}
	m.Own("a", true)
	if env := s.taskMirror.ChildEnv(); len(env) != 1 || env[0] != tasks.LiveEnv+"=a" {
		t.Fatalf("env %v", env)
	}
}
