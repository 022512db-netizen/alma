package herdr

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

const rtSession = "2d2e3f40-5a6b-4c7d-8e9f-a0b1c2d3e4f5"

// The runtime names a pane's tab from its Claude session, with the tool
// model, and keeps the title in turn-titles.json.
func TestRuntimeNamesTurns(t *testing.T) {
	dir, home := t.TempDir(), t.TempDir()
	transcript := filepath.Join(home, ".claude", "projects", "-w", rtSession+".jsonl")
	if err := os.MkdirAll(filepath.Dir(transcript), 0o755); err != nil {
		t.Fatal(err)
	}
	lines := `{"type":"user","uuid":"u1","timestamp":"2026-12-09T01:00:00.000Z","cwd":"/w","message":{"role":"user","content":"Fix the login bug in the auth form"}}
{"type":"assistant","uuid":"a1","timestamp":"2026-12-09T01:00:01.000Z","message":{"role":"assistant","content":[{"type":"text","text":"Looking at the form."}]}}
`
	if err := os.WriteFile(transcript, []byte(lines), 0o644); err != nil {
		t.Fatal(err)
	}
	snap := jobj(t, `{"panes":[{"pane_id":"w1:p1","tab_id":"w1:t1","workspace_id":"w1","agent":"claude","agent_status":"working","cwd":"/w","agent_session":{"agent":"claude","kind":"id","value":"`+rtSession+`"}}]}`)
	var mu sync.Mutex
	var asked []string
	run := func() (*Runtime, *fakeClock, *runtimeTimers) {
		clock, timers := newFakeClock(), &runtimeTimers{}
		return NewRuntime(RuntimeOptions{
			DataDir: dir,
			Old:     snapsClient(snap),
			NoCore:  true,
			Hub:     HerdrHubOptions{Present: func(s string) bool { return s == hereSock }, Home: home, Clock: clock},
			SummarizeTurn: func(turn string, done func(string, error)) {
				mu.Lock()
				asked = append(asked, turn)
				mu.Unlock()
				done("Fix login bug", nil)
			},
			Now:             func() float64 { return 1_800_000_000_000 },
			After:           timers.after,
			Every:           timers.everyMs,
			Getenv:          func(string) string { return "" },
			Home:            home,
			Lsof:            noLsof,
			ClaudeProcesses: noClaudes,
			Finders:         func(o SessionNamersOptions) SessionNamersOptions { return o },
		}), clock, timers
	}
	r, clock, timers := run()
	if r.TurnTitles == nil || r.Turns == nil {
		t.Fatal("no turn naming with a tool model")
	}
	if got, _, ok, err := r.turnTranscript("w1:p9"); got != nil || ok || err != nil {
		t.Fatalf("a pane the snapshot doesn't have: %v %v %v", got, ok, err)
	}
	r.Start()
	clock.Advance(2 * time.Second)
	r.Listener.Wait()

	deadline := time.Now().Add(10 * time.Second)
	for r.Sources.Turns.Get("w1:p1", rtSession) == "" && time.Now().Before(deadline) {
		timers.fire(0)
		time.Sleep(10 * time.Millisecond)
	}
	if got := r.Sources.Turns.Get("w1:p1", rtSession); got != "Fix login bug" {
		t.Fatalf("tab title %q", got)
	}
	mu.Lock()
	if len(asked) == 0 || !strings.Contains(asked[0], "Fix the login bug") {
		t.Fatalf("the model was asked %q", asked)
	}
	mu.Unlock()
	if got := r.Turns.TurnTitle("w1:p1", 0); got != "Fix login bug" {
		t.Fatalf("turnTitle %q", got)
	}
	// The titles are saved for the next run.
	for time.Now().Before(deadline) {
		if raw, err := os.ReadFile(filepath.Join(dir, "turn-titles.json")); err == nil && strings.Contains(string(raw), "Fix login bug") {
			break
		}
		timers.fire(turnTitleSaveDelayMS)
		time.Sleep(10 * time.Millisecond)
	}
	if raw, err := os.ReadFile(filepath.Join(dir, "turn-titles.json")); err != nil || !strings.Contains(string(raw), "Fix login bug") {
		t.Fatalf("turn-titles.json %q %v", raw, err)
	}

	// The next run names it from what this one read, even with the titles
	// lost: the transcript has other words now, which only a read tells.
	r.Stop()
	st, err := os.Stat(transcript)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(transcript, []byte(strings.Replace(lines, "login", "sound", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(transcript, st.ModTime(), st.ModTime()); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, "turn-titles.json")); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	had := len(asked)
	mu.Unlock()
	r, clock, timers = run()
	r.Start()
	defer r.Stop()
	clock.Advance(2 * time.Second)
	r.Listener.Wait()
	for deadline := time.Now().Add(10 * time.Second); r.Sources.Turns.Get("w1:p1", rtSession) == "" && time.Now().Before(deadline); {
		timers.fire(0)
		time.Sleep(10 * time.Millisecond)
	}
	mu.Lock()
	if got := r.Sources.Turns.Get("w1:p1", rtSession); got != "Fix login bug" || len(asked) != had {
		t.Fatalf("after a restart: tab title %q, asked %q", got, asked[had:])
	}
	mu.Unlock()

	// Without a tool model nothing is named, and nothing breaks.
	bare := NewRuntime(RuntimeOptions{DataDir: t.TempDir(), Old: snapsClient(nil), NoCore: true, Getenv: func(string) string { return "" }, Home: home, Lsof: noLsof, ClaudeProcesses: noClaudes})
	if bare.TurnTitles != nil || bare.Turns == nil {
		t.Fatal("bare runtime")
	}
	if got := bare.Turns.TurnTitle("w1:p1", 0); got != "" {
		t.Fatalf("bare title %q", got)
	}
}

func TestRuntimeTurnsMirrorNode(t *testing.T) {
	src := readNodeSource(t, "index.ts")
	for _, line := range []string{
		"this.turnTitles = options.summarizeTurn ? new TurnTitles(options.summarizeTurn, undefined, path.join(options.dataDir, 'turn-titles.json')) : null;",
		"this.nameNewPanes(message.snapshot);",
		"if (change.to === 'working') this.nameTurnForActivity(change.pane_id, 1_500);",
		"this.namePaneTurn(change.pane_id, change.to === 'working' ? 1_500 : 0);",
		"const turnTitle = this.turnTitle(change.pane_id);",
		"await this.prepareTranscript(paneId);",
		"const turn = readLatestTurn(found.transcript);",
		"svc.nameActivityTurns(svc.hub.currentSnapshot());",
	} {
		if !strings.Contains(src, line) {
			t.Errorf("index.ts no longer has %q", line)
		}
	}
}
