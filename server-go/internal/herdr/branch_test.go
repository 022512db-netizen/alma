package herdr

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
)

func TestForkPiTail(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "session.jsonl")
	raw := strings.Join([]string{
		`{"type":"session","version":3,"id":"orig","timestamp":"2026-12-01T00:00:00.000Z","cwd":"/tmp"}`,
		`{"type":"message","id":"m1","parentId":null,"timestamp":"2026-12-01T00:00:01.000Z","message":{"role":"user","content":[{"type":"text","text":"first"}]}}`,
		`{"type":"message","id":"m2","parentId":"m1","timestamp":"2026-12-01T00:00:02.000Z","message":{"role":"assistant","content":[{"type":"text","text":"reply one"}]}}`,
		`{"type":"message","id":"m3","parentId":"m2","timestamp":"2026-12-01T00:00:03.000Z","message":{"role":"user","content":[{"type":"text","text":"second"}]}}`,
		`{"type":"message","id":"m4","parentId":"m3","timestamp":"2026-12-01T00:00:04.000Z","message":{"role":"assistant","content":[{"type":"text","text":"reply two"}]}}`,
	}, "\n") + "\n"
	if err := os.WriteFile(file, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	fork, err := ForkPiTail(file, "new-pi-id", time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	if fork.SessionID != "new-pi-id" {
		t.Fatalf("session id: %q", fork.SessionID)
	}
	lines := rewindLines(t, fork.File)
	if len(lines) != 5 {
		t.Fatalf("want 5 lines (header + 4 entries), got %d", len(lines))
	}
	if got := lines[0].Val("parentSession"); got != file {
		t.Fatalf("parentSession = %v, want %q", got, file)
	}
	var ids []string
	for _, l := range lines[1:] {
		id, _ := l.Val("id").(string)
		ids = append(ids, id)
	}
	if !slices.Equal(ids, []string{"m1", "m2", "m3", "m4"}) {
		t.Fatalf("ids = %v", ids)
	}
}

func TestBranchRoute(t *testing.T) {
	dir, home := t.TempDir(), t.TempDir()
	work := filepath.Join(t.TempDir(), "work")
	if err := os.MkdirAll(work, 0o755); err != nil {
		t.Fatal(err)
	}
	conf := filepath.Join(home, ".claude")
	projects := filepath.Join(conf, "projects", "-x")
	const sid = "22222222-3333-4444-5555-666666666666"
	writeRows(t, filepath.Join(projects, sid+".jsonl"),
		`{"type":"user","uuid":"u1","sessionId":"`+sid+`","timestamp":"2026-12-10T10:00:00.000Z","message":{"role":"user","content":"first prompt"}}`,
		`{"type":"assistant","uuid":"a1","sessionId":"`+sid+`","timestamp":"2026-12-10T10:00:02.000Z","message":{"role":"assistant","content":[{"type":"text","text":"first reply"}]}}`,
		`{"type":"user","uuid":"u2","sessionId":"`+sid+`","timestamp":"2026-12-10T10:01:00.000Z","message":{"role":"user","content":"second prompt"}}`,
		`{"type":"assistant","uuid":"a2","sessionId":"`+sid+`","timestamp":"2026-12-10T10:01:02.000Z","message":{"role":"assistant","content":[{"type":"text","text":"second reply"}]}}`,
	)
	q := jsonx.MarshalString(work)
	session := `"agent_session":{"agent":"claude","kind":"id","value":"` + sid + `"}`
	snap := jobj(t, `{"workspaces":[{"workspace_id":"w1","label":"work"}],"panes":[`+
		`{"pane_id":"w1:p1","tab_id":"w1:t1","workspace_id":"w1","agent":"claude","agent_status":"idle","cwd":`+q+`,`+session+`},`+
		`{"pane_id":"w1:p2","tab_id":"w1:t2","workspace_id":"w1","agent":"agy","agent_status":"idle","cwd":`+q+`}`+
		`]}`)
	clock := newFakeClock()
	timers := &runtimeTimers{}
	b := &archiveBackend{fakeBackend: snapsClient(snap), answer: func(m string) (any, error) {
		switch m {
		case "pane.process_info":
			return jobj(t, `{"process_info":{"shell_pid":10,"foreground_process_group_id":20,"foreground_processes":[{"pid":20,"argv":["claude","--model","opus"],"cwd":`+q+`}]}}`), nil
		case "tab.create":
			return jobj(t, `{"pane_id":"w1:p9"}`), nil
		case "agent.start":
			return obj(), nil
		case "pane.report_agent_session":
			return obj(), nil
		}
		return obj(), nil
	}}
	r := NewRuntime(RuntimeOptions{
		DataDir:         dir,
		Old:             b,
		NoCore:          true,
		Hub:             HerdrHubOptions{Present: func(s string) bool { return s == hereSock }, Home: home, Clock: clock},
		Now:             func() float64 { return 1_765_000_000_000 },
		After:           timers.after,
		Every:           timers.everyMs,
		Getenv:          func(string) string { return "" },
		Home:            home,
		Lsof:            noLsof,
		ClaudeProcesses: noClaudes,
		ClaudeDirs:      func() []string { return []string{conf} },
		CodexHomes:      func() []string { return nil },
		Finders:         func(o SessionNamersOptions) SessionNamersOptions { return o },
	})
	r.Calls.Pause = func(int) {}
	r.Calls.Ps = func() string { return "" }
	r.Calls.Kill = func(float64, string) {}
	r.Calls.RandHex = func() string { return "abcd1234" }
	r.Start()
	t.Cleanup(r.Stop)
	clock.Advance(2e9)
	r.Listener.Wait()
	b.calls()
	reg := router.New("")
	s := &Service{DataDir: dir, Hub: newHub().hub, Runtime: r}
	s.Register(reg)
	post := func(body string, status int) *jsonx.Object {
		t.Helper()
		return routetest.Obj(t, reg, "POST", "/api/herdr/branch", body, status)
	}

	wantJSON(t, post(`{}`, 400), `{"error":{"code":"bad_request","message":"expected {pane_id, message_id?, mode?}"}}`)
	wantJSON(t, post(`{"pane_id":"w9:p9","message_id":"u1"}`, 200), `{"error":{"code":"pane_not_found","message":"no such pane"}}`)
	wantJSON(t, post(`{"pane_id":"w1:p2","message_id":"u1"}`, 200), `{"error":{"code":"unsupported_agent","message":"agy can't be branched"}}`)
	wantJSON(t, post(`{"pane_id":"w1:p1","message_id":"missing","mode":"before"}`, 200), `{"error":{"code":"message_not_found","message":"that message is not in the chat any more"}}`)

	// Branch after turn 1 (using assistant id a1): keeps u1 + a1, cuts before u2.
	got := post(`{"pane_id":"w1:p1","message_id":"a1","mode":"after"}`, 200)
	newSID, _ := got.Val("session_id").(string)
	wantJSON(t, got, `{"ok":true,"pane_id":"w1:p9","session_id":"`+newSID+`"}`)
	if len(newSID) != 36 || newSID == sid {
		t.Fatalf("new session id: %q", newSID)
	}
	var ids []string
	for _, l := range rewindLines(t, filepath.Join(projects, newSID+".jsonl")) {
		id, _ := l.Val("uuid").(string)
		ids = append(ids, id)
	}
	if !slices.Equal(ids, []string{"u1", "a1"}) {
		t.Fatalf("branch after a1 kept %v, want [u1 a1]", ids)
	}
	if calls := b.calls(); !strings.Contains(calls, "tab.create") || !strings.Contains(calls, "agent.start") || !strings.Contains(calls, newSID) {
		t.Fatalf("unexpected calls: %s", calls)
	}

	// Branch after final turn (a2): keeps all 4 lines.
	got2 := post(`{"pane_id":"w1:p1","message_id":"a2","mode":"after"}`, 200)
	newSID2, _ := got2.Val("session_id").(string)
	ids = nil
	for _, l := range rewindLines(t, filepath.Join(projects, newSID2+".jsonl")) {
		id, _ := l.Val("uuid").(string)
		ids = append(ids, id)
	}
	if !slices.Equal(ids, []string{"u1", "a1", "u2", "a2"}) {
		t.Fatalf("branch after a2 kept %v, want all 4", ids)
	}
	b.calls()

	// Branch before user message u2: keeps u1 + a1 and returns u2's text.
	got3 := post(`{"pane_id":"w1:p1","message_id":"u2","mode":"before"}`, 200)
	newSID3, _ := got3.Val("session_id").(string)
	wantJSON(t, got3, `{"ok":true,"pane_id":"w1:p9","session_id":"`+newSID3+`","text":"second prompt"}`)
	ids = nil
	for _, l := range rewindLines(t, filepath.Join(projects, newSID3+".jsonl")) {
		id, _ := l.Val("uuid").(string)
		ids = append(ids, id)
	}
	if !slices.Equal(ids, []string{"u1", "a1"}) {
		t.Fatalf("branch before u2 kept %v, want [u1 a1]", ids)
	}
	b.calls()

	// Branch before first user message u1: opens fresh tab (no session_id) with u1's text.
	got4 := post(`{"pane_id":"w1:p1","message_id":"u1","mode":"before"}`, 200)
	wantJSON(t, got4, `{"ok":true,"pane_id":"w1:p9","text":"first prompt"}`)
	if calls := b.calls(); strings.Contains(calls, "--resume") {
		t.Fatalf("fresh branch should not pass --resume: %s", calls)
	}
}
