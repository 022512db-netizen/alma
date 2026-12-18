package tasks

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAdopt(t *testing.T) {
	m := &Mirror{}
	f := func(k, v string) Field { return Field{K: k, V: json.RawMessage(v)} }
	if _, ok := m.Adopt("a", nil, []Field{f("status", `"running"`)}); ok {
		t.Fatal("adopted before the snapshot")
	}
	post(t, m, `{"snapshot":true,"records":[{"id":"a","text":"{\"id\":\"a\",\"status\":\"created\",\"updatedAt\":\"t0\",\"messages\":[]}","listText":"{\"id\":\"a\",\"status\":\"created\",\"updatedAt\":\"t0\"}"}]}`)
	adoptWait = 50 * time.Millisecond
	if _, ok := m.Adopt("missing", nil, []Field{f("status", `"running"`)}); ok {
		t.Fatal("adopted a record the copy does not hold")
	}
	rec, ok := m.Adopt("a", []Field{f("prompt", `"p"`)}, []Field{f("status", `"running"`), f("updatedAt", `"t1"`), {K: "gone"}})
	if !ok || rec.GetString("status") != "running" {
		t.Fatalf("adopt: %v %v", rec, ok)
	}
	if txt, _ := m.Get("a"); txt != `{"id":"a","status":"running","updatedAt":"t1","messages":[],"prompt":"p"}` {
		t.Fatalf("text %s", txt)
	}
	if got := m.List(); got != `[{"id":"a","status":"running","updatedAt":"t1","prompt":"p"}]` {
		t.Fatalf("list %s", got)
	}
	// A push Node built before it took the write: the write stays.
	post(t, m, `{"records":[{"id":"a","text":"{\"id\":\"a\",\"status\":\"created\",\"updatedAt\":\"t0\",\"messages\":[\"m\"]}","listText":"{\"id\":\"a\",\"status\":\"created\",\"updatedAt\":\"t0\"}"}]}`)
	if txt, _ := m.Get("a"); txt != `{"id":"a","status":"running","updatedAt":"t1","messages":["m"],"prompt":"p"}` {
		t.Fatalf("stale push: %s", txt)
	}
	// Node caught up: its pushes are the record again.
	post(t, m, `{"records":[{"id":"a","text":"{\"id\":\"a\",\"status\":\"running\",\"updatedAt\":\"t1\",\"messages\":[\"m\"],\"prompt\":\"p\"}","listText":"{\"id\":\"a\",\"status\":\"running\",\"updatedAt\":\"t1\",\"prompt\":\"p\"}"}]}`)
	post(t, m, `{"records":[{"id":"a","text":"{\"id\":\"a\",\"status\":\"failed\"}","listText":"{\"id\":\"a\",\"status\":\"failed\"}"}]}`)
	if txt, _ := m.Get("a"); txt != `{"id":"a","status":"failed"}` {
		t.Fatalf("after catching up: %s", txt)
	}
	// A record whose push arrives while Adopt waits.
	adoptWait = 5 * time.Second
	go func() {
		time.Sleep(20 * time.Millisecond)
		w := httptest.NewRecorder()
		m.ServeHTTP(w, httptest.NewRequest(http.MethodPost, MirrorPath, strings.NewReader(`{"records":[{"id":"late","text":"{\"id\":\"late\"}","listText":"{\"id\":\"late\"}"}]}`)))
	}()
	if rec, ok := m.Adopt("late", nil, []Field{f("status", `"running"`)}); !ok || rec.GetString("status") != "running" {
		t.Fatalf("late: %v %v", rec, ok)
	}
	// A start makes the record, last; Node owns its messages.
	rec, ok = m.Adopt("new", []Field{f("id", `"new"`), f("status", `"pending"`), f("updatedAt", `"t1"`), f("messages", `[]`)}, []Field{f("status", `"running"`), f("updatedAt", `"t2"`)})
	if !ok || rec.GetString("status") != "running" {
		t.Fatalf("start: %v %v", rec, ok)
	}
	if txt, _ := m.Get("new"); txt != `{"id":"new","status":"running","updatedAt":"t2","messages":[]}` {
		t.Fatalf("start text %s", txt)
	}
	if got := m.List(); !strings.HasSuffix(got, `{"id":"new","status":"running","updatedAt":"t2"}]`) {
		t.Fatalf("start list %s", got)
	}
	// Node took the write and changed the record since: its push stands.
	post(t, m, `{"records":[{"id":"new","text":"{\"id\":\"new\",\"status\":\"failed\",\"updatedAt\":\"t3\",\"messages\":[1]}","listText":"{\"id\":\"new\",\"status\":\"failed\",\"updatedAt\":\"t3\"}"}]}`)
	if txt, _ := m.Get("new"); txt != `{"id":"new","status":"failed","updatedAt":"t3","messages":[1]}` {
		t.Fatalf("newer push: %s", txt)
	}
	// A record Go cannot reproduce goes to Node.
	post(t, m, `{"records":[{"id":"s","text":"{\"id\":\"s\",\"x\":\"\\ud800\"}","listText":"{\"id\":\"s\"}"}]}`)
	if _, ok := m.Adopt("s", nil, []Field{f("status", `"running"`)}); ok {
		t.Fatal("adopted a lone surrogate")
	}
}

func TestAdoptStores(t *testing.T) {
	dir := t.TempDir()
	m := &Mirror{Dir: dir}
	now := time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
	post(t, m, `{"snapshot":true,"records":[{"id":"a","text":"{\"id\":\"a\",\"updatedAt\":\"`+now+`\"}","listText":"{\"id\":\"a\"}"}]}`)
	if _, ok := m.Adopt("a", nil, []Field{{K: "status", V: json.RawMessage(`"completed"`)}}); !ok {
		t.Fatal("not adopted")
	}
	raw, err := os.ReadFile(filepath.Join(dir, "tasks.json"))
	if err != nil {
		t.Fatal(err)
	}
	if want := "[\n  {\n    \"id\": \"a\",\n    \"updatedAt\": \"" + now + "\",\n    \"status\": \"completed\"\n  }\n]"; string(raw) != want {
		t.Fatalf("tasks.json %q", raw)
	}
}

// A record whose text quotes a backslash before "ud…" (a Windows path, code
// quoting an escape) or holds an escaped pair is Go's to write; only a lone
// surrogate is Node's, and not even that when the run is Go's alone
// (Discord: SongRenShuo: "Go's copy of the records cannot take it").
func TestAdoptSurrogateText(t *testing.T) {
	f := func(k, v string) Field { return Field{K: k, V: json.RawMessage(v)} }
	for _, c := range []struct {
		name, prompt string
		lone         bool
	}{
		{"windows path", `"C:\\courses\\udemy\\udf"`, false},
		{"quoted escape", `"emoji = \"\\ud83d\\ude00\""`, false},
		{"pair", `"\ud83d\ude00"`, false},
		{"lone high", `"x\ud83dy"`, true},
		{"lone low", `"\ude00"`, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			m := &Mirror{}
			post(t, m, `{"snapshot":true,"records":[]}`)
			if _, ok := m.Adopt("a", []Field{f("id", `"a"`), f("prompt", c.prompt)}, []Field{f("status", `"running"`)}); !ok {
				t.Fatal("start")
			}
			// The start wrote the text through Go: a lone surrogate became
			// U+FFFD there. Node's push holds it as JSON.stringify does.
			if c.lone {
				m.mu.Lock()
				m.recs["a"].text = `{"id":"a","prompt":` + c.prompt + `}`
				m.mu.Unlock()
			}
			_, ok := m.Adopt("a", nil, []Field{f("status", `"completed"`)})
			if ok == c.lone {
				t.Fatalf("adopt ok=%v, lone=%v", ok, c.lone)
			}
			m.Own("a", true)
			if _, ok := m.Adopt("a", nil, []Field{f("status", `"completed"`)}); !ok {
				t.Fatal("Go's own run refused")
			}
		})
	}
	if loneSurrogate(`\\ud800`) || !loneSurrogate(`\\\ud800`) || loneSurrogate(`\ud83d\ude00`) || !loneSurrogate(`\ud83d\u0041`) {
		t.Fatal("scanner")
	}
}
