package herdr

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
)

// GET /api/herdr/ongoing and goesOn on a runtime: a Claude Code chat with a
// goal not yet met; a chat with no transcript; a pane with no agent.
func TestOngoingRoute(t *testing.T) {
	dir, home := t.TempDir(), t.TempDir()
	conf := filepath.Join(home, ".claude")
	transcript := filepath.Join(conf, "projects", "-w", rtSession+".jsonl")
	os.MkdirAll(filepath.Dir(transcript), 0o755)
	const now = 1_800_000_000_000
	at := time.UnixMilli(now - 60_000).UTC().Format("2006-01-02T15:04:05.000Z")
	lines := `{"type":"user","uuid":"u1","timestamp":"` + at + `","cwd":"/w","message":{"role":"user","content":"Ship it"}}
{"type":"attachment","timestamp":"` + at + `","attachment":{"type":"goal_status","met":false,"sentinel":true,"condition":"CI green"}}
`
	if err := os.WriteFile(transcript, []byte(lines), 0o644); err != nil {
		t.Fatal(err)
	}
	snap := jobj(t, `{"panes":[{"pane_id":"w1:p1","tab_id":"w1:t1","workspace_id":"w1","agent":"claude","agent_status":"idle","cwd":"/w","agent_session":{"agent":"claude","kind":"id","value":"`+rtSession+`"}},
		{"pane_id":"w1:p2","tab_id":"w1:t1","workspace_id":"w1","agent":"claude","agent_status":"idle","cwd":"/w","agent_session":{"agent":"claude","kind":"id","value":"0b5e7d1c-0000-4000-8000-000000000000"}},
		{"pane_id":"w1:p3","tab_id":"w1:t1","workspace_id":"w1","agent":null,"cwd":"/w"}]}`)
	clock := newFakeClock()
	timers := &runtimeTimers{}
	r := NewRuntime(RuntimeOptions{
		DataDir:         dir,
		Old:             snapsClient(snap),
		NoCore:          true,
		Hub:             HerdrHubOptions{Present: func(s string) bool { return s == hereSock }, Home: home, Clock: clock},
		Now:             func() float64 { return now },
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
	reg := router.New("")
	s := &Service{DataDir: dir, Hub: newHub().hub, Runtime: r}
	s.Register(reg)

	ms := js(float64(now - 60_000))
	goal := `{"goal":{"objective":"CI green","status":"active","since":` + ms + `,"at":` + ms + `,"checks":0,"last":null,"earlier":[]},"loop":null}`
	wantJSON(t, routetest.Obj(t, reg, "GET", "/api/herdr/ongoing", "", 200), `{"ongoing":{"w1:p1":`+goal+`},"now":1800000000000}`)
	wantJSON(t, routetest.Obj(t, reg, "GET", "/api/herdr/ongoing?pane=w1:p1", "", 200), `{"ongoing":{"w1:p1":`+goal+`},"now":1800000000000}`)
	wantJSON(t, routetest.Obj(t, reg, "GET", "/api/herdr/ongoing?pane=w1:p2", "", 200), `{"ongoing":{},"now":1800000000000}`)
	// Two panes asked for is no pane named (Express gives an array).
	wantJSON(t, routetest.Obj(t, reg, "GET", "/api/herdr/ongoing?pane=w1:p2&pane=w1:p3", "", 200), `{"ongoing":{"w1:p1":`+goal+`},"now":1800000000000}`)
	for pane, want := range map[string]bool{"w1:p1": true, "w1:p2": false, "w1:p3": false, "w9:p9": false} {
		if got := r.GoesOn(pane); got != want {
			t.Errorf("GoesOn(%s) = %v", pane, got)
		}
	}
	// The goal met: nothing keeps the chat awake.
	f, err := os.OpenFile(transcript, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	f.WriteString(`{"type":"attachment","timestamp":"` + at + `","attachment":{"type":"goal_status","met":true,"condition":"CI green","reason":"all green"}}` + "\n")
	f.Close()
	if r.GoesOn("w1:p1") {
		t.Error("met goal goes on")
	}
}

func TestOngoingIndexSource(t *testing.T) {
	src := readNodeSource(t, "index.ts")
	for _, line := range []string{
		"if ((only && p.pane_id !== only) || this.remoteAddress(p.pane_id)) continue;",
		"const agent = p.agent_session?.agent ?? p.agent ?? '';",
		"const kind = ongoingKind(agent);",
		"if ('error' in found || found.transcript.format !== kind) continue;",
		"const d = this.ongoing.detail(kind, found.transcript.path, found.sessionId);",
		"return (await this.ongoing.ofWhole(kind, found.transcript.path, found.sessionId)) !== null;",
		"const mainRuns = !asks && (agyBusy || this.piRunsByTranscript(id, p) || this.piGoalGoesOn(id, p));",
		"if (this.remoteAddress(id) || !isPiAgent(p.agent) || !s?.value || !s.kind || (p.agent_status !== 'idle' && p.agent_status !== 'done')) {",
		"Math.max(1_000, e.mtime + PI_GOAL_GAP_MS - now + 250)",
		"const pane = typeof req.query.pane === 'string' && req.query.pane ? req.query.pane : undefined;",
		"res.json({ ongoing: await svc.ongoingDetails(pane), now: Date.now() });",
	} {
		if !strings.Contains(src, line) {
			t.Errorf("index.ts no longer has %q", line)
		}
	}
}
