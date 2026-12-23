package herdr

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

func lostTerminal(address, state, reason string, code any, keep bool, finished float64, cwd string) *jsonx.Object {
	return obj("address", address, "state", state, "reason", reason, "exit_code", code, "keep", keep, "finished_ms", finished, "cwd", cwd, "labels", obj())
}

func lostTab(id, address string) *jsonx.Object {
	return obj("id", id, "name", "tab "+id, "root", obj("id", "b"+id, "type", "split", "children", []any{
		obj("id", "x"+id, "type", "block", "content", obj("terminal", address)),
	}))
}

func newLostSource(t *testing.T, running bool) (*ccallHC, *CoreSource, string) {
	dir := t.TempDir()
	h := &ccallHC{
		made: 100,
		terminals: []any{
			obj("address", "t1", "state", "live", "cwd", dir),
			lostTerminal("t2", "finished", "exited", 1.0, true, 5_000, dir),
			lostTerminal("t3", "finished", "exited", 1.0, true, 5_900, dir),
			lostTerminal("t4", "finished", "exited", 0.0, true, 5_000, dir),      // typed exit
			lostTerminal("t5", "finished", "killed", nil, true, 5_000, dir),      // closed
			lostTerminal("t6", "finished", "exited", 1.0, false, 5_000, dir),     // a command, not kept
			lostTerminal("t7", "finished", "exited", 1.0, true, 5_000, dir),      // its tab is closed
			lostTerminal("t8", "finished", "exited", 1.0, true, 60_000, dir),     // ended alone
			lostTerminal("mini/t9", "finished", "exited", 1.0, true, 5_000, dir), // another machine's
			lostTerminal("t10", "finished", "exited", 130.0, true, 5_000, dir),   // ctrl+c, then exit
		},
		machines: []any{},
		doc: obj("version", 1.0, "value", obj("spaces", []any{
			obj("id", "s1", "name", "one", "tabs", []any{lostTab("a", "t1"), lostTab("b", "t2"), lostTab("c", "t4"), lostTab("d", "t5"), lostTab("e", "t6")}),
			obj("id", "s2", "name", "two", "tabs", []any{lostTab("f", "t3"), lostTab("g", "t8"), lostTab("h", "mini/t9"), lostTab("i", "t10")}),
		})),
	}
	src := NewCoreSource(h, CoreSourceOptions{
		Home:       dir,
		AppRunning: func() bool { return running },
		Now:        func() float64 { return 1_000 },
		Hex:        func() string { return "0102" },
	})
	return h, src, dir
}

func TestLostTerminals(t *testing.T) {
	_, src, dir := newLostSource(t, false)
	lost, err := src.LostTerminals()
	if err != nil {
		t.Fatal(err)
	}
	want := []LostPane{{PaneID: "hc:t2", Cwd: dir, Together: true}, {PaneID: "hc:t3", Cwd: dir, Together: true}, {PaneID: "hc:t8", Cwd: dir}}
	if len(lost) != len(want) {
		t.Fatalf("lost %+v, want %+v", lost, want)
	}
	for i := range want {
		if lost[i] != want[i] {
			t.Errorf("lost[%d] = %+v, want %+v", i, lost[i], want[i])
		}
	}
	// Herdr.app's own window is open: the app keeps it.
	_, src, _ = newLostSource(t, true)
	if lost, err := src.LostTerminals(); err != nil || len(lost) != 0 {
		t.Fatalf("with Herdr.app open: %+v, %v", lost, err)
	}
}

func TestReopenTerminalKeepsItsTab(t *testing.T) {
	h, src, dir := newLostSource(t, false)
	h.conflicts = 1 // the window changed under it once
	pane, tab, ws, err := src.ReopenTerminal("hc:t3", dir)
	if err != nil {
		t.Fatal(err)
	}
	if pane != "hc:t100" || tab != "hc:f" || ws != "hc:s2" {
		t.Fatalf("reopened as %s in %s of %s", pane, tab, ws)
	}
	labels := jsonx.MarshalString(h.find("t100").Val("labels"))
	if labels != `{"`+SpaceLabel+`":"s2","`+TabLabel+`":"f"}` {
		t.Fatalf("labels %s", labels)
	}
	doc := jsonx.MarshalString(h.doc)
	if strings.Contains(doc, `"t3"`) || !strings.Contains(doc, `{"terminal":"t100"}`) || !strings.Contains(doc, `"name":"tab f"`) {
		t.Fatalf("window %s", doc)
	}
	// Its tab closed meanwhile: no shell is left running.
	if _, _, _, err := src.ReopenTerminal("hc:t7", dir); err == nil {
		t.Fatal("reopened a closed tab")
	}
	if h.find("t101") != nil {
		t.Fatal("left a shell")
	}
	// A folder that is gone: the home folder, not an error.
	if _, _, _, err := src.ReopenTerminal("hc:t2", filepath.Join(dir, "gone")); err != nil {
		t.Fatal(err)
	}
	if got := h.find("t101").Val("cwd"); got != dir {
		t.Fatalf("cwd %v", got)
	}
}

// lostRig is a sweep over a snapshot the test changes.
type lostRig struct {
	t        *testing.T
	dir      string
	clock    float64
	panes    []any
	lost     []LostPane
	lostErr  error
	openErr  error
	opened   []string
	typed    map[string]bool
	prefs    SleepPrefs
	asleep   *HerdrSleep
	sweep    *SleepSweep
	kicks    int
	lostAsks int
}

func newLostRig(t *testing.T) *lostRig {
	g := &lostRig{t: t, dir: t.TempDir(), clock: 1_800_000_000_000, typed: map[string]bool{}, prefs: SleepPrefs{SleepEnabled: true, SleepMinutes: 30}}
	g.start()
	return g
}

// start is Alma started: what it remembers is on disk.
func (g *lostRig) start() {
	now := func() float64 { return g.clock }
	g.asleep = NewHerdrSleep(filepath.Join(g.dir, "sleeping.json"), nil)
	g.asleep.Now = now
	old := func(string, any, time.Duration) (any, error) { return nil, errors.New("no process") }
	r := NewCallRouter(g.dir, old, nil, func() (bool, bool) { return true, false }, func() *jsonx.Object {
		return obj("workspaces", []any{}, "panes", g.panes)
	}, func() {})
	g.sweep = &SleepSweep{
		Calls:     &SleepCalls{Router: r, Asleep: g.asleep, Now: now, Pause: func(int) {}, Kick: func() { g.kicks++ }},
		Exits:     NewAgentExits(filepath.Join(g.dir, "agents-seen.json")),
		Online:    func() bool { return true },
		MaySweep:  func() bool { return true },
		Prefs:     func() SleepPrefs { return g.prefs },
		TypedInto: func(id string) bool { return g.typed[id] },
		Lost: func() ([]LostPane, error) {
			g.lostAsks++
			return g.lost, g.lostErr
		},
		Reopen: func(id, cwd string) (string, string, string, error) {
			if g.openErr != nil {
				return "", "", "", g.openErr
			}
			g.opened = append(g.opened, id+"@"+cwd)
			pane := id + "n"
			g.panes = append(g.panes, obj("pane_id", pane, "tab_id", "hc:tab", "workspace_id", "hc:ws", "cwd", cwd))
			return pane, "hc:tab", "hc:ws", nil
		},
		AfterRestart: true,
		Warnf:        func(string, ...any) {},
	}
}

func (g *lostRig) tick() int {
	g.clock += 5_000
	return g.sweep.NoteExits()
}

func agentPane(id, session, cwd string) *jsonx.Object {
	return obj("pane_id", id, "tab_id", "hc:tab", "workspace_id", "hc:ws", "agent", "claude", "agent_session", obj("agent", "claude", "kind", "id", "value", session), "cwd", cwd)
}

func shellPane(id, cwd string) *jsonx.Object {
	return obj("pane_id", id, "tab_id", "hc:tab", "workspace_id", "hc:ws", "cwd", cwd)
}

func (g *lostRig) expect(what, opened string) {
	g.t.Helper()
	if got := strings.Join(g.opened, " "); got != opened {
		g.t.Fatalf("%s: opened %q, want %q", what, got, opened)
	}
}

// An update of the shell ended every terminal at once: each comes back in its
// tab, the chats asleep on their sessions (Discord: Taichi94).
func TestTerminalsEndedTogetherComeBack(t *testing.T) {
	g := newLostRig(t)
	g.asleep.Add(obj("pane_id", "hc:t3", "tab_id", "hc:tab", "workspace_id", "hc:ws", "agent", "codex", "agent_session", obj("value", "S3"), "args", []any{"-m", "x"}, "cwd", "/c", "asleep", true))
	g.panes = []any{agentPane("hc:t1", "S1", "/a"), shellPane("hc:t2", "/b"), shellPane("hc:t3", "/c"), shellPane("hc:keep", "/k")}
	g.tick()
	if g.lostAsks != 0 {
		t.Fatal("asked for lost terminals with none gone")
	}
	g.panes = []any{shellPane("hc:keep", "/k")}
	g.lost = []LostPane{{"hc:t1", "/x", true}, {"hc:t2", "/x", true}, {"hc:t3", "/x", true}, {"hc:old", "/x", true}}
	kicks := g.kicks
	if n := g.tick(); n != 3 {
		t.Fatalf("opened %d", n)
	}
	g.expect("together", "hc:t1@/a hc:t2@/b hc:t3@/c")
	if g.kicks == kicks {
		t.Fatal("no kick")
	}
	e := g.asleep.Get("hc:t1n")
	if e == nil || e.Val("asleep") != true || e.Val("agent") != "claude" || routeField(e, "agent_session", "value") != "S1" || e.Val("tab_id") != "hc:tab" {
		t.Fatalf("t1's chat: %s", jsonx.MarshalString(e))
	}
	if g.asleep.Has("hc:t2n") {
		t.Fatal("a plain shell asleep")
	}
	e = g.asleep.Get("hc:t3n")
	if e == nil || routeField(e, "agent_session", "value") != "S3" || jsonx.MarshalString(e.Val("args")) != `["-m","x"]` {
		t.Fatalf("t3's chat: %s", jsonx.MarshalString(e))
	}
	if g.asleep.Has("hc:t1") || g.asleep.Has("hc:t3") || g.sweep.Exits.Get("hc:t1") != nil {
		t.Fatal("the old panes are still remembered")
	}
	// Nothing more to do, and the shells that end again are left.
	g.tick()
	g.panes = []any{shellPane("hc:keep", "/k")}
	g.lost = []LostPane{{"hc:t1n", "/x", true}, {"hc:t2n", "/x", true}, {"hc:t3n", "/x", true}}
	g.tick()
	g.expect("again", "hc:t1@/a hc:t2@/b hc:t3@/c")
}

func TestLostTerminalsLeftAlone(t *testing.T) {
	g := newLostRig(t)
	g.panes = []any{agentPane("hc:quit", "S1", "/a"), agentPane("hc:crash", "S2", "/b"), shellPane("hc:sh", "/c"), agentPane("hc:closed", "S4", "/d"), agentPane("hc:moved", "S5", "/e")}
	g.typed["hc:quit"] = true
	g.tick()
	g.typed = map[string]bool{}
	// Each ended alone; hc:closed is in no list; hc:moved's session runs elsewhere.
	g.panes = []any{agentPane("hc:other", "S5", "/e")}
	g.lost = []LostPane{{"hc:quit", "", false}, {"hc:crash", "", false}, {"hc:sh", "", false}, {"hc:moved", "", true}}
	g.tick()
	g.expect("alone", "hc:crash@/b")
	asks := g.lostAsks
	g.tick()
	if g.lostAsks != asks {
		t.Fatal("asks on with nothing left to open")
	}
}

func TestLostTerminalsTriedAgain(t *testing.T) {
	g := newLostRig(t)
	for _, id := range []string{"a", "b", "c", "d", "e", "f"} {
		g.panes = append(g.panes, agentPane("hc:"+id, "S"+id, "/"+id))
		g.lost = append(g.lost, LostPane{"hc:" + id, "", true})
	}
	g.tick()
	g.panes = []any{shellPane("hc:keep", "/k")}
	g.lostErr = errors.New("busy")
	g.tick()
	g.lostErr, g.openErr = nil, errors.New("the new version is being installed")
	g.tick()
	g.expect("failed", "")
	g.openErr = nil
	// Four at a time, those not tried yet first.
	g.tick()
	g.expect("first", "hc:e@/e hc:f@/f hc:a@/a hc:b@/b")
	g.tick()
	g.expect("then", "hc:e@/e hc:f@/f hc:a@/a hc:b@/b hc:c@/c hc:d@/d")
}

// Lost while Alma was closed (it was updated, or the computer was off): the
// chats it remembers come back; a shell nobody knows of doesn't.
func TestLostWhileAlmaWasClosed(t *testing.T) {
	g := newLostRig(t)
	g.asleep.Add(obj("pane_id", "hc:t2", "agent", "claude", "agent_session", obj("value", "S2"), "cwd", "/b", "asleep", true))
	g.panes = []any{agentPane("hc:t1", "S1", "/a"), shellPane("hc:t2", "/b"), shellPane("hc:t3", "/c")}
	g.tick()
	g.start()
	g.panes = []any{shellPane("hc:keep", "/k")}
	g.lost = []LostPane{{"hc:t1", "", true}, {"hc:t2", "", true}, {"hc:t3", "", true}}
	g.tick()
	g.expect("after a start", "hc:t1@/a hc:t2@/b")
}

// The computer restarted: Herdr Core started plain shells in the panes. Each
// chat is asleep, with its terminal open on the screen or not, and with
// sleeping switched off too (Discord: lgtm).
func TestAgentsAfterARestart(t *testing.T) {
	for _, on := range []bool{true, false} {
		g := newLostRig(t)
		g.prefs.SleepEnabled = on
		g.panes = []any{agentPane("hc:t1", "S1", "/a"), agentPane("hc:t2", "S2", "/b")}
		g.tick()
		g.start()
		g.sweep.AtTerminal = func(string) bool { return true } // both terminals on the screen
		g.panes = []any{shellPane("hc:t1", "/a"), shellPane("hc:t2", "/b")}
		g.typed["hc:t2"] = true // typing there already
		for i := 0; i < 10; i++ {
			g.tick()
		}
		if !g.asleep.Has("hc:t1") || g.asleep.Has("hc:t2") {
			t.Fatalf("sleeping on=%v: t1 asleep %v, t2 asleep %v", on, g.asleep.Has("hc:t1"), g.asleep.Has("hc:t2"))
		}
	}
	// With sleeping off, an agent that quits while Alma runs leaves its shell.
	g := newLostRig(t)
	g.prefs.SleepEnabled = false
	g.panes = []any{agentPane("hc:t1", "S1", "/a")}
	g.tick()
	g.panes = []any{shellPane("hc:t1", "/a")}
	for i := 0; i < 10; i++ {
		g.tick()
	}
	if g.asleep.Has("hc:t1") {
		t.Fatal("asleep with sleeping off")
	}
}

func TestTypedIntoIsNotAnOpenView(t *testing.T) {
	clock := 1_000_000.0
	u := &PaneUse{Now: func() float64 { return clock }}
	closeView := u.ViewingTerminal("hc:t1")
	if !u.AtTerminal("hc:t1", clock) || u.TypedInto("hc:t1", clock) {
		t.Fatal("an open view")
	}
	closeView()
	if !u.AtTerminal("hc:t1", clock) || u.TypedInto("hc:t1", clock) {
		t.Fatal("a view just closed")
	}
	u.Typed("hc:t1")
	if !u.TypedInto("hc:t1", clock) || u.TypedInto("hc:t1", clock+TypedQuitMS+1) {
		t.Fatal("typed")
	}
}
