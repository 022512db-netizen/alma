package tasks

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestSeedAndOwn(t *testing.T) {
	dir := t.TempDir()
	m := &Mirror{Dir: dir}
	if !m.Seed([]Record{
		{ID: "a", Text: `{"id":"a","updatedAt":"2099-01-01T00:00:00.000Z","messages":[]}`, ListText: `{"id":"a","updatedAt":"2099-01-01T00:00:00.000Z"}`},
		{ID: "", Text: "{}", ListText: "{}"},
		{ID: "b", Text: `{"id":"b"}`, ListText: `{"id":"b"}`},
	}) || !m.Ready() {
		t.Fatal("seed did not make the copy ready")
	}
	if m.Seed(nil) {
		t.Fatal("a ready copy was seeded again")
	}
	if got := m.List(); got != `[{"id":"a","updatedAt":"2099-01-01T00:00:00.000Z"},{"id":"b"}]` {
		t.Fatalf("list %s", got)
	}
	if env := m.ChildEnv(); env != nil {
		t.Fatalf("env with no run: %v", env)
	}

	// A run Go starts alone: Adopt makes the record and writes tasks.json.
	m.Own("g", true)
	if _, ok := m.Adopt("g", []Field{{K: "id", V: json.RawMessage(`"g"`)}, {K: "status", V: json.RawMessage(`"running"`)},
		{K: "updatedAt", V: json.RawMessage(`"2099-01-02T00:00:00.000Z"`)}}, nil); !ok {
		t.Fatal("adopt on the seeded copy")
	}
	if !m.Running("g") {
		t.Fatal("an owned run is running")
	}
	data, err := os.ReadFile(filepath.Join(dir, "tasks.json"))
	if err != nil || !strings.Contains(string(data), `"status": "running"`) {
		t.Fatalf("tasks.json %s %v", data, err)
	}
	m.Own("a", true)
	if env := m.ChildEnv(); !reflect.DeepEqual(env, []string{LiveEnv + "=a,g"}) {
		t.Fatalf("env %v", env)
	}
	m.Own("a", false)

	// A woken Node's snapshot: it loaded the file before Go made g's last
	// write, and says nothing runs. Go's run keeps its record and its flag.
	post(t, m, `{"snapshot":true,"records":[{"id":"b","text":"{\"id\":\"b\",\"v\":2}","listText":"{\"id\":\"b\",\"v\":2}","running":false},`+
		`{"id":"g","text":"{\"id\":\"g\",\"status\":\"stale\"}","listText":"{\"id\":\"g\",\"status\":\"stale\"}","running":false}]}`)
	if got := m.List(); got != `[{"id":"b","v":2},{"id":"g","status":"running","updatedAt":"2099-01-02T00:00:00.000Z"}]` {
		t.Fatalf("after the snapshot %s", got)
	}
	if !m.Running("g") {
		t.Fatal("the snapshot stopped Go's run")
	}
	post(t, m, `{"records":[{"id":"g","text":"{\"id\":\"g\",\"x\":1}","listText":"{\"id\":\"g\",\"x\":1}"}],"running":{"g":false}}`)
	if txt, _ := m.Get("g"); strings.Contains(txt, `"x"`) || !m.Running("g") {
		t.Fatalf("a push changed Go's run: %s %v", txt, m.Running("g"))
	}

	// One Go made after Node loaded the file is kept, last.
	m.Own("h", true)
	if _, ok := m.Adopt("h", []Field{{K: "id", V: json.RawMessage(`"h"`)}}, nil); !ok {
		t.Fatal("adopt h")
	}
	post(t, m, `{"snapshot":true,"records":[{"id":"b","text":"{\"id\":\"b\"}","listText":"{\"id\":\"b\"}"}]}`)
	if got := m.List(); got != `[{"id":"b"},{"id":"g","status":"running","updatedAt":"2099-01-02T00:00:00.000Z"},{"id":"h"}]` {
		t.Fatalf("after the second snapshot %s", got)
	}

	// Done: Node's pushes reach the record again, under the keys Go wrote
	// (pinned until a push shows them: a woken Node's copy is behind).
	m.Own("g", false)
	if m.Running("g") || !reflect.DeepEqual(m.Owned(), []string{"h"}) {
		t.Fatalf("after the run: running %v owned %v", m.Running("g"), m.Owned())
	}
	post(t, m, `{"records":[{"id":"g","text":"{\"id\":\"g\",\"x\":1}","listText":"{\"id\":\"g\",\"x\":1}"}]}`)
	if txt, _ := m.Get("g"); txt != `{"id":"g","x":1,"status":"running","updatedAt":"2099-01-02T00:00:00.000Z"}` {
		t.Fatalf("Node's push after the run: %s", txt)
	}
}
