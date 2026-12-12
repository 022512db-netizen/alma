package server

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/alma/server-go/internal/store"
)

// G22: tasks.json read as taskManager's loadTasks reads it.
func TestG22IdleTasks(t *testing.T) {
	p := filepath.Join(t.TempDir(), "tasks.json")
	old := idleTaskFile
	idleTaskFile = func() (string, error) { return p, nil }
	defer func() { idleTaskFile = old }()

	if recs, ok := loadIdleTasks(); !ok || len(recs) != 0 {
		t.Fatalf("missing file: %v %v", recs, ok)
	}
	for _, c := range []struct {
		in   string
		ok   bool
		list string
	}{
		{`{"a":1}`, true, ``},
		{`[{"id":"b","status":"completed","messages":[1],"z":1,"2":"x"},{"id":""},{"nope":1},{"id":"c","status":"failed"},{"id":"b","status":"completed","v":2}]`, true, `{"id":"b","status":"completed","v":2}|{"id":"c","status":"failed"}`},
		{`[{"id":"r","status":"running"}]`, false, ``},
		{`[{"id":"r","status":"created"}]`, false, ``},
		{`[{"id":7}]`, false, ``},
		{`[null]`, false, ``},
		{`[{"id":"s","t":"\ud800"}]`, true, `{"id":"s","t":"\ud800"}`}, // G456
		{`[`, false, ``},
	} {
		if err := os.WriteFile(p, []byte(c.in), 0o644); err != nil {
			t.Fatal(err)
		}
		recs, ok := loadIdleTasks()
		if ok != c.ok {
			t.Fatalf("%s: ok=%v", c.in, ok)
		}
		got := ""
		for i, r := range recs {
			if i > 0 {
				got += "|"
			}
			got += r.listText
		}
		if got != c.list {
			t.Fatalf("%s: %s", c.in, got)
		}
	}
	// Key order and messages: the record keeps JS's own key order, and op get
	// keeps the messages.
	os.WriteFile(p, []byte(`[{"id":"k","b":1,"10":2,"1":3,"messages":[{"role":"user"}]}]`), 0o644)
	recs, ok := loadIdleTasks()
	if !ok || len(recs) != 1 || recs[0].text != `{"1":3,"10":2,"id":"k","b":1,"messages":[{"role":"user"}]}` || recs[0].listText != `{"1":3,"10":2,"id":"k","b":1}` {
		t.Fatalf("order: %+v", recs)
	}
}

// G22: restoreLoops' scan of the threads' metadata.loop.
func TestG22ActiveLoops(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), store.DBFile))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	if _, err := db.Exec(`CREATE TABLE chat_threads (id TEXT PRIMARY KEY, prompt_app_id TEXT, metadata TEXT)`); err != nil {
		t.Fatal(err)
	}
	ins := func(id, app, meta string) {
		var a any
		if app != "" {
			a = app
		}
		if _, err := db.Exec(`INSERT INTO chat_threads VALUES (?, ?, ?)`, id, a, meta); err != nil {
			t.Fatal(err)
		}
	}
	ins("t0", "", `{}`)
	ins("t1", "", `{"loop":{"prompt":"x","stoppedAt":5}}`)
	ins("t2", "", `{"loop":null,"note":"loop"}`)
	ins("t3", "app", `{"loop":{"prompt":"x"}}`)
	ins("t4", "", `["loop"]`)
	if n, sure := activeLoops(ctx, db); n != 0 || !sure {
		t.Fatalf("none active: %d %v", n, sure)
	}
	if r := loopsBootNeed(ctx, db); r != "" {
		t.Fatalf("boot: %q", r)
	}
	ins("t5", "", `{"loop":{"prompt":"x","stoppedAt":null}}`)
	if n, sure := activeLoops(ctx, db); n != 1 || !sure {
		t.Fatalf("one active: %d %v", n, sure)
	}
	if r := loopsBootNeed(ctx, db); r != "thread loops" {
		t.Fatalf("boot: %q", r)
	}
	t.Setenv("ALMA_NODE_GEN_LAZY_LOOPS", "1")
	if r := loopsBootNeed(ctx, db); r != "" {
		t.Fatalf("kill switch: %q", r)
	}
}
