package acpsession

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

// acp-session-lifecycle.test.ts, against a fake agent and a fake clock.

type mgrAgent struct {
	pid     int
	mu      sync.Mutex
	cancels []string
	closed  bool
}

func (a *mgrAgent) Pid() int { return a.pid }
func (a *mgrAgent) SessionCancel(id string) {
	a.mu.Lock()
	a.cancels = append(a.cancels, id)
	a.mu.Unlock()
}
func (a *mgrAgent) Close() { a.mu.Lock(); a.closed = true; a.mu.Unlock() }

type mgrRig struct {
	t        *testing.T
	m        *Manager
	mu       sync.Mutex
	now      time.Time
	spawns   []SpawnRequest
	agents   []*mgrAgent
	disposed []string // key, "!" suffix when immediate
	writes   map[string][]TurnState
	removed  []string
	table    []ProcessInfo
	killed   []TurnCommandPlan
	pending  []string
	ctxTurn  [2]string
}

func newRig(t *testing.T) *mgrRig {
	r := &mgrRig{t: t, now: time.Unix(1_700_000_000, 0), writes: map[string][]TurnState{}}
	r.m = NewManager(ManagerDeps{
		Host: fakeHost(t, nil),
		Now:  func() time.Time { r.mu.Lock(); defer r.mu.Unlock(); return r.now },
		Spawn: func(req SpawnRequest) (Agent, error) {
			r.mu.Lock()
			defer r.mu.Unlock()
			r.spawns = append(r.spawns, req)
			a := &mgrAgent{pid: 200}
			r.agents = append(r.agents, a)
			return a, nil
		},
		Dispose: func(s *Session, imm bool) {
			r.mu.Lock()
			defer r.mu.Unlock()
			k := s.Key
			if imm {
				k += "!"
			}
			r.disposed = append(r.disposed, k)
		},
		ClaudeExecutableEnv: func(string, []string, map[string]*string) map[string]string { return nil },
		ListProcesses:       func() []ProcessInfo { r.mu.Lock(); defer r.mu.Unlock(); return r.table },
		KillTurnCommands: func(p TurnCommandPlan) int {
			r.mu.Lock()
			defer r.mu.Unlock()
			r.killed = append(r.killed, p)
			return len(p.Pids)
		},
		WriteTurnState: func(f string, st TurnState) {
			r.mu.Lock()
			defer r.mu.Unlock()
			r.writes[f] = append(r.writes[f], st)
		},
		RemoveTurnFile: func(f string) { r.mu.Lock(); defer r.mu.Unlock(); r.removed = append(r.removed, f) },
		TurnDir:        filepath.Join(t.TempDir(), "alma-acp-turns"),
		APIPort:        "23001",
		OwnPid:         alma,
		TurnContext: func(context.Context) (string, string) {
			r.mu.Lock()
			defer r.mu.Unlock()
			return r.ctxTurn[0], r.ctxTurn[1]
		},
		CancelGrace:       50 * time.Millisecond,
		OnPendingCleanup:  func(tid string) { r.pending = append(r.pending, tid) },
		Log:               func(string, ...any) {},
		DisableAutoReaper: true,
	})
	return r
}

func (r *mgrRig) advance(d time.Duration) { r.mu.Lock(); r.now = r.now.Add(d); r.mu.Unlock() }
func (r *mgrRig) disposedKeys() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string{}, r.disposed...)
}

func (r *mgrRig) session(tid string, cfg ...SessionConfig) *Session {
	r.t.Helper()
	c := SessionConfig{Command: "codex-acp", Cwd: "/w"}
	if len(cfg) > 0 {
		c = cfg[0]
	}
	s, err := r.m.GetOrCreate(tid, "p", c)
	if err != nil {
		r.t.Fatal(err)
	}
	return s
}

func TestManagerTTLReap(t *testing.T) {
	r := newRig(t)
	r.session("t1")
	r.advance(AcpIdleTTL - time.Second)
	if got := r.m.ReapIdle(r.m.d.Now()); len(got) != 0 {
		t.Fatalf("early: %v", got)
	}
	r.advance(time.Second)
	if got := r.m.ReapIdle(r.m.d.Now()); !reflect.DeepEqual(got, []string{"t1:p"}) || r.m.Has("t1", "p") {
		t.Fatalf("reap: %v", got)
	}
	if len(r.removed) != 1 || !reflect.DeepEqual(r.disposedKeys(), []string{"t1:p"}) {
		t.Fatalf("%v %v", r.removed, r.disposed)
	}
}

func TestManagerNeverReapsInFlight(t *testing.T) {
	r := newRig(t)
	s := r.session("t1")
	release := make(chan struct{})
	started := make(chan struct{})
	done := make(chan struct{})
	go func() {
		r.m.Prompt(context.Background(), s, "sid", func() (any, error) { close(started); <-release; return nil, nil })
		close(done)
	}()
	<-started
	r.advance(AcpIdleTTL * 3)
	if got := r.m.ReapIdle(r.m.d.Now()); len(got) != 0 {
		t.Fatalf("reaped mid-prompt: %v", got)
	}
	close(release)
	<-done
	// The settle restarted the clock: still alive right after.
	if !r.m.Has("t1", "p") {
		t.Fatal("reaped on settle")
	}
	r.advance(AcpIdleTTL)
	if got := r.m.ReapIdle(r.m.d.Now()); len(got) != 1 {
		t.Fatalf("after: %v", got)
	}
}

func TestManagerReuseTouches(t *testing.T) {
	r := newRig(t)
	a := r.session("t1")
	r.advance(AcpIdleTTL - time.Minute)
	if b := r.session("t1"); b != a || len(r.spawns) != 1 {
		t.Fatal("not reused")
	}
	r.advance(2 * time.Minute)
	if got := r.m.ReapIdle(r.m.d.Now()); len(got) != 0 {
		t.Fatalf("reuse did not restart the clock: %v", got)
	}
}

func TestManagerIdleCap(t *testing.T) {
	r := newRig(t)
	for _, id := range []string{"a", "b", "c", "d", "e", "f"} {
		r.session(id)
		r.advance(time.Minute)
	}
	r.advance(2 * time.Minute)
	got := r.m.ReapIdle(r.m.d.Now())
	if !reflect.DeepEqual(got, []string{"a:p", "b:p"}) {
		t.Fatalf("cap: %v", got)
	}
	var alive []bool
	for _, id := range []string{"a", "b", "c", "d", "e", "f"} {
		alive = append(alive, r.m.Has(id, "p"))
	}
	if !reflect.DeepEqual(alive, []bool{false, false, true, true, true, true}) {
		t.Fatal(alive)
	}
}

func TestManagerCapSparesFresh(t *testing.T) {
	r := newRig(t)
	for _, id := range []string{"a", "b", "c", "d", "e"} {
		r.session(id)
	}
	r.advance(time.Minute)
	if got := r.m.ReapIdle(r.m.d.Now()); len(got) != 0 {
		t.Fatalf("took a just-created agent: %v", got)
	}
}

func TestManagerCancel(t *testing.T) {
	r := newRig(t)
	s := r.session("t1")
	a := r.agents[0]
	// Honoured: the prompt ends on cancel; the session stays.
	ctx, cancel := context.WithCancel(context.Background())
	stop := make(chan struct{})
	started := make(chan struct{})
	go func() {
		<-started
		cancel()
		time.Sleep(5 * time.Millisecond)
		close(stop)
	}()
	r.m.Prompt(ctx, s, "sid", func() (any, error) { close(started); <-stop; return nil, errors.New("cancelled") })
	time.Sleep(100 * time.Millisecond)
	if !reflect.DeepEqual(a.cancels, []string{"sid"}) || !r.m.Has("t1", "p") || len(r.disposedKeys()) != 0 {
		t.Fatalf("honoured: %v %v", a.cancels, r.disposed)
	}
	// Ignored: the agent keeps the prompt open past the grace → disposed.
	ctx2, cancel2 := context.WithCancel(context.Background())
	hang := make(chan struct{})
	started2 := make(chan struct{})
	go func() { <-started2; cancel2() }()
	go r.m.Prompt(ctx2, s, "sid", func() (any, error) { close(started2); <-hang; return nil, nil })
	deadline := time.Now().Add(2 * time.Second)
	for r.m.Has("t1", "p") && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	close(hang)
	if r.m.Has("t1", "p") || !reflect.DeepEqual(r.disposedKeys(), []string{"t1:p"}) {
		t.Fatalf("ignored: %v", r.disposed)
	}
}

func TestManagerQuitAndCleanups(t *testing.T) {
	r := newRig(t)
	r.session("t1")
	r.m.GetOrCreate("t1", "q", SessionConfig{Command: "x", Cwd: "/w"})
	r.m.GetOrCreate("t1", "z", SessionConfig{Command: "x", Cwd: "/w"})
	r.session("t2")
	if n := r.m.CleanupOtherProviders("t1", "p"); n != 2 || !r.m.Has("t1", "p") || r.m.Has("t1", "q") {
		t.Fatal(n)
	}
	r.m.CleanupThread("t1")
	if r.m.Has("t1", "p") || !reflect.DeepEqual(r.pending, []string{"t1"}) {
		t.Fatal("thread cleanup")
	}
	r.m.CleanupAll()
	if got := r.disposedKeys(); !reflect.DeepEqual(got, []string{"t1:q", "t1:z", "t1:p", "t2:p!"}) {
		t.Fatalf("%v", got)
	}
	if len(r.m.Info()) != 0 {
		t.Fatal("left")
	}
}

func TestManagerRecreateOnCwdOrEnv(t *testing.T) {
	r := newRig(t)
	a := r.session("t1")
	b := r.session("t1", SessionConfig{Command: "codex-acp", Cwd: "/other"})
	if a == b || !reflect.DeepEqual(r.disposedKeys(), []string{"t1:p"}) || len(r.spawns) != 2 {
		t.Fatal("cwd change")
	}
	k := "sk"
	c := r.session("t1", SessionConfig{Command: "codex-acp", Cwd: "/other", APIProviderEnv: map[string]*string{"ANTHROPIC_API_KEY": &k}})
	if c == b || len(r.spawns) != 3 {
		t.Fatal("env change")
	}
	k2 := "sk"
	if d := r.session("t1", SessionConfig{Command: "codex-acp", Cwd: "/other", APIProviderEnv: map[string]*string{"ANTHROPIC_API_KEY": &k2}}); d != c {
		t.Fatal("equal env recreated")
	}
}

func TestManagerSpawnEnvAndTurnFile(t *testing.T) {
	r := newRig(t)
	s := r.session("t1")
	env := r.spawns[0].Env
	if env["ALMA_THREAD_ID"] != "t1" || !strings.Contains(env[TurnFileEnv], "alma-acp-turns") || !strings.HasSuffix(env[TurnFileEnv], ".json") || env[TurnFileEnv] != s.TurnFile {
		t.Fatalf("env: %v", env)
	}
	if env["ALMA_API_URL"] != "http://localhost:23001" {
		t.Fatal(env["ALMA_API_URL"])
	}
	if w := r.writes[s.TurnFile]; len(w) != 1 || w[0] != (TurnState{ThreadID: "t1"}) {
		t.Fatalf("first write: %v", w)
	}
	// A subagent's session runs its commands under the parent thread.
	sub, _ := r.m.GetOrCreate("sub-1", "p", SessionConfig{Command: "codex-acp", Cwd: "/w", RequestThreadID: "parent"})
	if r.spawns[1].Env["ALMA_THREAD_ID"] != "parent" || sub.AlmaThreadID != "parent" {
		t.Fatal(r.spawns[1].Env)
	}
	if sub.TurnFile == s.TurnFile {
		t.Fatal("two threads share a turn file")
	}
	// Each prompt writes its message; the end clears it.
	r.ctxTurn = [2]string{"t1", "m-1"}
	r.m.Prompt(context.Background(), s, "sid", func() (any, error) { return nil, nil })
	want := []TurnState{{ThreadID: "t1"}, {ThreadID: "t1", MessageID: "m-1"}, {ThreadID: "t1"}}
	if got := r.writes[s.TurnFile]; !reflect.DeepEqual(got, want) {
		t.Fatalf("%v", got)
	}
	r.m.CleanupForProvider("t1", "p")
	if len(r.removed) != 1 || r.removed[0] != s.TurnFile {
		t.Fatalf("removed %v", r.removed)
	}
}

func TestManagerStopKillsTurnCommands(t *testing.T) {
	r := newRig(t)
	r.table = before
	s := r.session("t1")
	ctx, cancel := context.WithCancel(context.Background())
	stop := make(chan struct{})
	r.m.Prompt(ctx, s, "sid", func() (any, error) {
		// The baseline read runs in the background; let it land.
		time.Sleep(20 * time.Millisecond)
		r.mu.Lock()
		r.table = during
		r.mu.Unlock()
		go func() { cancel(); time.Sleep(20 * time.Millisecond); close(stop) }()
		<-stop
		return nil, nil
	})
	deadline := time.Now().Add(2 * time.Second)
	for {
		r.mu.Lock()
		n := len(r.killed)
		r.mu.Unlock()
		if n > 0 || time.Now().After(deadline) {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.killed) != 1 || !reflect.DeepEqual(sorted(r.killed[0].Pids), []int{300, 301, 302}) || !reflect.DeepEqual(r.killed[0].Groups, []int{300}) {
		t.Fatalf("%+v", r.killed)
	}
}

func TestManagerStopWithoutBaselineKillsNothing(t *testing.T) {
	r := newRig(t)
	s := r.session("t1") // empty ps table: no baseline
	if n := r.m.killTurnCommands(s); n != 0 || len(r.killed) != 0 {
		t.Fatal(n)
	}
}

func TestManagerCommandsAndModels(t *testing.T) {
	r := newRig(t)
	s, _ := r.m.GetOrCreate("t1", "p", SessionConfig{Command: "x", Cwd: "/w", LinkedProviderID: "lp", TargetModelID: "m", PassthroughModelIDs: []string{"a", "b"}})
	var got [][]AvailableCommand
	unsub := r.m.SubscribeCommands("t1", "p", func(c []AvailableCommand) { got = append(got, c) })
	r.m.SetAvailableCommands(s, []AvailableCommand{{Name: "init"}})
	unsub()
	r.m.SetAvailableCommands(s, []AvailableCommand{{Name: "x"}})
	if len(got) != 1 || r.m.AvailableCommands("t1", "p")[0].Name != "x" || len(r.m.AvailableCommands("no", "p")) != 0 {
		t.Fatal(got)
	}
	r.m.SetSessionModel("t1", "p", "opus")
	if s.CurrentModelID() != "opus" || r.m.TargetModelForLinkedProvider("lp") != "m" || !reflect.DeepEqual(r.m.PassthroughModelsForLinkedProvider("lp"), []string{"a", "b"}) {
		t.Fatal("models")
	}
	b, _ := json.Marshal(r.m.Info())
	if !strings.Contains(string(b), `"threadId":"t1"`) {
		t.Fatal(string(b))
	}
}
