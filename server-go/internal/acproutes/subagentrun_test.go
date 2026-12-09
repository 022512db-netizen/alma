package acproutes

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/acpsession"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
)

func writeFile(t *testing.T, p, s string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

func appendFile(t *testing.T, p, s string) {
	t.Helper()
	f, err := os.OpenFile(p, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString(s); err != nil {
		t.Fatal(err)
	}
}

// TestG187FoldSubagentRun: the words, thinking and tool calls with their
// results, as foldSubagentRun folds them.
func TestG187FoldSubagentRun(t *testing.T) {
	lines := []string{
		`{"type":"assistant","message":{"content":[{"type":"thinking","thinking":"plan"},{"type":"text","text":"  "},{"type":"tool_use","id":"c1","name":"Read","input":{"file_path":"/a"}},{"type":"tool_use","id":"c2","name":"Bash","input":null}]}}`,
		`{"type":"queue-operation","message":{"content":[{"type":"text","text":"skipped"}]}}`,
		`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"c1","content":[{"type":"text","text":"one"},{"type":"image"},{"type":"text","text":""},null]},{"type":"tool_result","tool_use_id":"c2","is_error":true,"content":""},{"type":"tool_result","tool_use_id":"zz","content":"x"}]}}`,
		`not json`,
		`{"type":"assistant","message":{"content":[{"type":"tool_use","id":"c1","name":"Read","input":{}},{"type":"text","text":"done"}]}}`,
	}
	var parts []*jsonx.Object
	tools := map[string]int{}
	foldSubagentRun(lines, &parts, tools)
	got := jsonx.MarshalString(Run{Found: true, Parts: parts}.Object())
	want := `{"found":true,"finished":false,"parts":[` +
		`{"type":"reasoning","text":"plan"},` +
		`{"type":"dynamic-tool","toolName":"Read","toolCallId":"c1","state":"output-available","input":{"file_path":"/a"},"output":"one\n[image]"},` +
		`{"type":"dynamic-tool","toolName":"Bash","toolCallId":"c2","state":"output-error","input":{},"errorText":"Error"},` +
		`{"type":"text","text":"done"}]}`
	if got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
	long := strings.Repeat("é", runOutputChars-1) + "😀x"
	if c := clip(long); c != strings.Repeat("é", runOutputChars-1)+"\n…" {
		t.Fatalf("clip: %d", len(c))
	}
	if c := clip("short"); c != "short" {
		t.Fatal(c)
	}
}

// TestG187SubagentRunRoute: the route finds the meta file by the Task
// call's id, reads what was appended since, and calls a run finished when
// the meta file says so or the transcript went quiet.
func TestG187SubagentRunRoute(t *testing.T) {
	home := t.TempDir()
	cfg := filepath.Join(t.TempDir(), "cfg")
	env := map[string]string{"CLAUDE_CONFIG_DIR": cfg}
	now := time.Now()
	s := &Service{Host: acpsession.Host{Home: home, Getenv: func(k string) string { return env[k] }}, Now: func() time.Time { return now }}
	r := router.New("")
	s.Register(r)
	get := func(target string) string {
		t.Helper()
		return jsonx.MarshalString(routetest.Obj(t, r, http.MethodGet, target, "", 200))
	}
	const none = `{"found":false,"finished":false,"parts":[]}`
	if got := get("/api/acp/subagents/toolu_1"); got != none {
		t.Fatal(got)
	}
	dir := filepath.Join(home, ".claude", "projects", "-p", "sess", "subagents")
	meta := filepath.Join(dir, "agent-a.meta.json")
	writeFile(t, meta, `{"toolUseId":"toolu_1"}`)
	writeFile(t, filepath.Join(dir, "agent-a.jsonl"), `{"type":"assistant","message":{"content":[{"type":"text","text":"hi"}]}}`+"\n"+`{"type":"assistant","message":{"content":[{"type":"text","text":"par`)
	// A miss is remembered for two seconds.
	if got := get("/api/acp/subagents/toolu_1"); got != none {
		t.Fatalf("within the miss window: %s", got)
	}
	now = now.Add(3 * time.Second)
	if got := get("/api/acp/subagents/toolu_1"); got != `{"found":true,"finished":false,"parts":[{"type":"text","text":"hi"}]}` {
		t.Fatal(got)
	}
	// The half line is read once it is whole.
	appendFile(t, filepath.Join(dir, "agent-a.jsonl"), `tial"}]}}`+"\n")
	writeFile(t, meta, `{"toolUseId":"toolu_1","finished":true}`)
	if got := get("/api/acp/subagents/toolu_1"); got != `{"found":true,"finished":true,"parts":[{"type":"text","text":"hi"},{"type":"text","text":"partial"}]}` {
		t.Fatal(got)
	}

	// CLAUDE_CONFIG_DIR too; since skips folders older than it, less a minute.
	dir2 := filepath.Join(cfg, "projects", "-q", "s2", "subagents")
	writeFile(t, filepath.Join(dir2, "agent-b.meta.json"), `{"toolUseId":"toolu_2"}`)
	writeFile(t, filepath.Join(dir2, "agent-b.jsonl"), `{"type":"assistant","message":{"content":[{"type":"text","text":"b"}]}}`+"\n")
	old := time.Now().Add(-time.Hour)
	for _, p := range []string{dir2, filepath.Join(dir2, "agent-b.meta.json"), filepath.Join(dir2, "agent-b.jsonl")} {
		if err := os.Chtimes(p, old, old); err != nil {
			t.Fatal(err)
		}
	}
	since := time.Now().UnixMilli()
	if got := get("/api/acp/subagents/toolu_2?since=" + jsonx.MarshalString(since)); got != none {
		t.Fatalf("stale folder read: %s", got)
	}
	now = now.Add(3 * time.Second)
	// The transcript has been quiet for an hour: the run is over.
	if got := get("/api/acp/subagents/toolu_2?since=x"); got != `{"found":true,"finished":true,"parts":[{"type":"text","text":"b"}]}` {
		t.Fatal(got)
	}
	// An id that is not a tool-use id is never looked up.
	if got := get("/api/acp/subagents/a.b"); got != none {
		t.Fatal(got)
	}
}
