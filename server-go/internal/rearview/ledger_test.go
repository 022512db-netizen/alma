package rearview

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
)

func ledgerLines(t *testing.T, dir string) []map[string]any {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, "rearview", "ledger.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	var out []map[string]any
	for _, l := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		var m map[string]any
		if err := json.Unmarshal([]byte(l), &m); err != nil {
			t.Fatalf("line %q: %v", l, err)
		}
		out = append(out, m)
	}
	return out
}

func TestLedgerChain(t *testing.T) {
	dir := t.TempDir()
	l := &Ledger{UserData: dir}
	l.Begin("k", "turn", "thread-1")
	l.Visit("k", "bash", "✓")
	l.Visit("k", "read", "!")
	l.Visit("k", "bash", "!")
	l.Visit("k", "bash", "✓") // only downgrades
	l.Visit("k", "nope", "!") // not a waypoint
	l.End("k", "✓")
	l.Begin("a", "agent", "")
	l.Begin("a", "agent", "") // the first closes as '?'
	l.End("a", "!")
	l.End("missing", "!")
	l.Flush()
	lines := ledgerLines(t, dir)
	if len(lines) != 3 {
		t.Fatalf("lines = %v", lines)
	}
	if lines[0]["c"] != "turn>bash!>read!" || lines[0]["m"] != "✓" {
		t.Errorf("line 0 = %v", lines[0])
	}
	if x, _ := lines[0]["x"].(map[string]any); x["threadId"] != "thread-1" {
		t.Errorf("line 0 x = %v", lines[0]["x"])
	}
	if lines[1]["c"] != "agent" || lines[1]["m"] != "?" || lines[1]["x"] != nil {
		t.Errorf("line 1 = %v", lines[1])
	}
	if lines[2]["m"] != "!" {
		t.Errorf("line 2 = %v", lines[2])
	}
	if !regexp.MustCompile(`^rv_[0-9a-z]{8}$`).MatchString(lines[0]["i"].(string)) ||
		!regexp.MustCompile(`^\d{4}-\d\d-\d\dT\d\d:\d\dZ$`).MatchString(lines[0]["t"].(string)) {
		t.Errorf("id/time = %v %v", lines[0]["i"], lines[0]["t"])
	}
	raw, _ := os.ReadFile(filepath.Join(dir, "rearview", "ledger.jsonl"))
	if !strings.HasPrefix(string(raw), `{"i":`) {
		t.Errorf("key order: %s", raw)
	}
	meta, _ := os.ReadFile(filepath.Join(dir, "rearview", "meta.json"))
	if string(meta) != `{"count":3,"lastMilestone":0}` {
		t.Errorf("meta = %s", meta)
	}
}

func TestLedgerLoadAndMilestone(t *testing.T) {
	dir := t.TempDir()
	rv := filepath.Join(dir, "rearview")
	os.MkdirAll(rv, 0o755)
	os.WriteFile(filepath.Join(rv, "meta.json"), []byte(`{"count":99,"lastMilestone":0,"ackedMilestone":7}`), 0o644)
	var mu sync.Mutex
	var hits []float64
	done := make(chan struct{})
	l := &Ledger{UserData: dir, Milestone: func(hit float64) {
		mu.Lock()
		hits = append(hits, hit)
		mu.Unlock()
		close(done)
	}}
	l.Begin("k", "support", "")
	l.End("k", "✓")
	<-done
	l.Flush()
	if len(hits) != 1 || hits[0] != 100 {
		t.Errorf("hits = %v", hits)
	}
	meta, _ := os.ReadFile(filepath.Join(rv, "meta.json"))
	if string(meta) != `{"count":100,"lastMilestone":100,"ackedMilestone":7}` {
		t.Errorf("meta = %s", meta)
	}
	if st := l.State(); !st.Enabled || st.Dir != rv || st.Count != 100 {
		t.Errorf("state = %+v", st)
	}

	// No meta.json: the count is the ledger's lines.
	dir2 := t.TempDir()
	os.MkdirAll(filepath.Join(dir2, "rearview"), 0o755)
	os.WriteFile(filepath.Join(dir2, "rearview", "ledger.jsonl"), []byte("{}\n\n{}\n  \n"), 0o644)
	if st := (&Ledger{UserData: dir2}).State(); st.Count != 2 {
		t.Errorf("counted %v", st.Count)
	}
	// A meta.json that is not JSON disables the ledger.
	dir3 := t.TempDir()
	os.MkdirAll(filepath.Join(dir3, "rearview"), 0o755)
	os.WriteFile(filepath.Join(dir3, "rearview", "meta.json"), []byte("{"), 0o644)
	l3 := &Ledger{UserData: dir3}
	l3.Begin("k", "turn", "")
	l3.End("k", "✓")
	l3.Flush()
	if st := l3.State(); st.Enabled {
		t.Errorf("enabled with a bad meta.json")
	}
	if _, err := os.Stat(filepath.Join(dir3, "rearview", "ledger.jsonl")); err == nil {
		t.Errorf("a disabled ledger wrote")
	}
}

func TestLedgerServeNode(t *testing.T) {
	dir := t.TempDir()
	l := &Ledger{UserData: dir}
	post := func(body string) (int, map[string]any) {
		w := httptest.NewRecorder()
		l.ServeNode(w, httptest.NewRequest(http.MethodPost, NodeBridgePath, strings.NewReader(body)))
		var m map[string]any
		json.Unmarshal(w.Body.Bytes(), &m)
		return w.Code, m
	}
	for _, b := range []string{
		`{"op":"begin","key":"k","root":"turn","threadId":"t1"}`,
		`{"op":"visit","key":"k","waypoint":"grep","mark":"?"}`,
		`{"op":"end","key":"k","mark":"✓"}`,
	} {
		if code, m := post(b); code != 200 || m["ok"] != true {
			t.Fatalf("%s: %d %v", b, code, m)
		}
	}
	code, m := post(`{"op":"sync"}`)
	if code != 200 || m["enabled"] != true || m["dir"] != filepath.Join(dir, "rearview") || m["count"] != 1.0 {
		t.Errorf("sync = %d %v", code, m)
	}
	if lines := ledgerLines(t, dir); len(lines) != 1 || lines[0]["c"] != "turn>grep?" {
		t.Errorf("lines = %v", lines)
	}
	if code, _ := post(`{"op":"ack"}`); code != 200 {
		t.Errorf("ack = %d", code)
	}
	meta, _ := os.ReadFile(filepath.Join(dir, "rearview", "meta.json"))
	if !strings.Contains(string(meta), `"ackedMilestone":0`) {
		t.Errorf("meta = %s", meta)
	}
	for _, b := range []string{
		`{"op":"begin","key":"","root":"turn"}`,
		`{"op":"begin","key":"k","root":"nope"}`,
		`{"op":"end","key":"k","mark":"x"}`,
		`{"op":"visit","key":"k","mark":"✓"}`,
		`{`,
	} {
		if code, _ := post(b); code != 400 {
			t.Errorf("%s: %d, want 400", b, code)
		}
	}
}

func TestOwnedRoutes(t *testing.T) {
	dir := t.TempDir()
	l := &Ledger{UserData: dir}
	s := &Service{Ledger: l}
	l.Begin("k", "turn", "")
	l.End("k", "✓")
	// Queued only: a read writes it out first.
	got, err := s.SearchEntries(t.Context(), 10)
	if err != nil || len(got) != 1 {
		t.Fatalf("entries = %v %v", got, err)
	}
	st, err := s.sync(httptest.NewRequest(http.MethodGet, "/", nil))
	if err != nil || st.Count != 1 {
		t.Errorf("sync = %+v %v", st, err)
	}
}
