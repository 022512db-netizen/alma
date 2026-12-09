package herdr

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// G145: a chat's replies and lines as boardHerdrHost() reads them (index.ts
// lastReplyOf, messagesOf, sessionFileOf), from its agent's session file.
func TestG145BoardReads(t *testing.T) {
	dir, home := t.TempDir(), t.TempDir()
	conf := filepath.Join(home, ".claude")
	transcript := filepath.Join(conf, "projects", "-w", rtSession+".jsonl")
	os.MkdirAll(filepath.Dir(transcript), 0o755)
	lines := `{"type":"user","uuid":"u1","timestamp":"2027-01-15T08:00:00.000Z","cwd":"/w","message":{"role":"user","content":"hi"}}
{"type":"assistant","uuid":"a1","parentUuid":"u1","timestamp":"2027-01-15T08:00:01.000Z","cwd":"/w","message":{"id":"m1","role":"assistant","content":[{"type":"text","text":"Hello."}]}}
{"type":"user","uuid":"u2","parentUuid":"a1","timestamp":"2027-01-15T08:00:02.000Z","cwd":"/w","message":{"role":"user","content":"fix the login bug"}}
{"type":"assistant","uuid":"a2","parentUuid":"u2","timestamp":"2027-01-15T08:00:03.000Z","cwd":"/w","message":{"id":"m2","role":"assistant","content":[{"type":"text","text":"  Fixed: the token was stale.  "}]}}
`
	if err := os.WriteFile(transcript, []byte(lines), 0o644); err != nil {
		t.Fatal(err)
	}
	snap := jobj(t, `{"panes":[{"pane_id":"w1:p1","tab_id":"w1:t1","workspace_id":"w1","agent":"claude","agent_status":"idle","cwd":"/w","agent_session":{"agent":"claude","kind":"id","value":"`+rtSession+`"}},
		{"pane_id":"w1:p3","tab_id":"w1:t1","workspace_id":"w1","agent":null,"cwd":"/w3"}]}`)
	old := &rbOld{fakeBackend: snapsClient(snap)}
	clock := newFakeClock()
	timers := &runtimeTimers{}
	r := NewRuntime(RuntimeOptions{
		DataDir:         dir,
		Old:             old,
		NoCore:          true,
		Hub:             HerdrHubOptions{Present: func(s string) bool { return s == hereSock }, Home: home, Clock: clock},
		Now:             func() float64 { return 1_800_000_000_000 },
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
	r.Start()
	t.Cleanup(r.Stop)
	clock.Advance(2e9)
	r.Listener.Wait()

	if got, ok := r.LastReplyOf("w1:p1"); !ok || got != "Fixed: the token was stale." {
		t.Fatal(got, ok)
	}
	if _, ok := r.LastReplyOf("w1:p3"); ok {
		t.Fatal("a reply from a shell")
	}
	wantJSON(t, r.MessagesOf("w1:p1", 3), `[{"role":"assistant","text":"Hello."},{"role":"user","text":"fix the login bug"},{"role":"assistant","text":"Fixed: the token was stale."}]`)
	wantJSON(t, r.MessagesOf("w1:p1", 10), `[{"role":"user","text":"hi"},{"role":"assistant","text":"Hello."},{"role":"user","text":"fix the login bug"},{"role":"assistant","text":"Fixed: the token was stale."}]`)
	if r.MessagesOf("w1:p3", 3) != nil || r.MessagesOf("w9:p9", 3) != nil {
		t.Fatal("lines of a chat with no transcript")
	}

	s := &Service{DataDir: dir, Runtime: r}
	ctx := context.Background()
	for body, want := range map[string]string{
		`{"op":"sessionFile","pane":"w1:p1"}`:        `{"value":` + jsonx.MarshalString(transcript) + `}`,
		`{"op":"sessionFile","pane":"w1:p3"}`:        `{"value":null}`,
		`{"op":"lastReply","pane":"w1:p1"}`:          `{"value":"Fixed: the token was stale."}`,
		`{"op":"messages","pane":"w1:p1","limit":1}`: `{"value":[{"role":"assistant","text":"Fixed: the token was stale."}]}`,
	} {
		if got := s.BoardOp(ctx, jobj(t, body)).String(); got != want {
			t.Errorf("%s:\n got %s\nwant %s", body, got, want)
		}
	}
	if got := (&Service{}).BoardOp(ctx, jobj(t, `{"op":"ensureOnline"}`)).String(); got != `{"error":{"rpc":true,"code":"herdr_unavailable","message":"Alma's server could not reach herdr"}}` {
		t.Fatal(got)
	}
}
