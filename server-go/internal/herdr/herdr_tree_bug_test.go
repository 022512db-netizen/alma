package herdr

import (
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/herdrtranscript"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/store"
)

func TestHubSnapshotTreeParentPostPassAndAncestorWalk(t *testing.T) {
	term := func(addr, state, parent string, pid float64, fgName string) *jsonx.Object {
		o := obj("address", addr, "cwd", "/work/proj", "state", state)
		if parent != "" {
			o.Set("parent", parent)
		}
		if pid > 0 {
			o.Set("foreground", obj("pid", pid, "name", fgName))
		}
		return o
	}
	terminals := []any{
		term("t-main", "live", "", 100, "omp"),
		term("t-c1", "live", "t-main", 101, "omp"),
		term("t-c2", "live", "t-main", 102, "omp"),
		term("t-c3", "live", "t-main", 103, "omp"),
		term("t-mid", "finished", "t-main", 0, ""),
		term("t-c4", "live", "t-mid", 104, "omp"),
	}
	leaf := func(addr string) *jsonx.Object {
		return obj("type", "leaf", "content", obj("terminal", addr))
	}
	layout := obj("spaces", []any{
		obj("id", "s1", "folder", "/work/proj", "name", "proj", "tabs", []any{
			obj("id", "tab-c1", "root", leaf("t-c1")),
			obj("id", "tab-c2", "root", leaf("t-c2")),
			obj("id", "tab-main", "root", leaf("t-main")),
		}),
	})
	snap := CoreSnapshot(terminals, layout, func(*jsonx.Object, string) any { return nil }, "", nil, nil)
	byID := map[string]*jsonx.Object{}
	for _, v := range snap.Panes {
		p := objOf(v)
		id, _ := p.Val("pane_id").(string)
		byID[id] = p
	}
	if _, has := byID["hc:t-main"].Get("parent_pane_id"); has {
		t.Fatalf("main pane should not have parent_pane_id")
	}
	for _, id := range []string{"hc:t-c1", "hc:t-c2", "hc:t-c3", "hc:t-c4"} {
		if got, _ := byID[id].Val("parent_pane_id").(string); got != "hc:t-main" {
			t.Fatalf("%s parent_pane_id = %q, want hc:t-main", id, got)
		}
	}
	if got, _ := byID["hc:t-c4"].Val("tab_id").(string); got != "hc:tab-main" {
		t.Fatalf("grandchild hc:t-c4 tab_id = %q, want hc:tab-main", got)
	}
}

func TestCoreSessionsFourSimultaneousOmpChildrenIsolation(t *testing.T) {
	home := t.TempDir()
	cwd := "/work/proj"
	ompDir := filepath.Join(home, ".omp", "agent", "sessions", "--work-proj--")
	if err := os.MkdirAll(ompDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeOmp := func(at float64, id, ask string, mtime float64, activateAt float64) {
		iso := time.UnixMilli(int64(at)).UTC().Format("2006-01-02T15-04-05-000Z")
		file := filepath.Join(ompDir, iso+"_"+id+".jsonl")
		lines := `{"type":"session","id":"` + id + "\"}\n" +
			`{"type":"message","message":{"role":"user","content":[{"type":"text","text":"` + ask + `"}]}}` + "\n"
		if activateAt > 0 {
			actISO := time.UnixMilli(int64(activateAt)).UTC().Format("2006-01-02T15:04:05.000Z")
			lines += `{"type":"custom","customType":"omp:session-activated","timestamp":"` + actISO + `"}` + "\n"
		}
		if err := os.WriteFile(file, []byte(lines), 0o644); err != nil {
			t.Fatal(err)
		}
		mt := time.UnixMilli(int64(mtime))
		if err := os.Chtimes(file, mt, mt); err != nil {
			t.Fatal(err)
		}
	}

	base := float64(time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC).UnixMilli())
	now := base + 60_000
	claude := NewCoreClaude(CoreClaudeDeps{Home: home, Now: func() float64 { return now }})
	claude.SetProcesses(&Processes{By: map[int]ProcessInfo{
		100: {PPID: 1, Start: base, Command: "omp"},
		101: {PPID: 1, Start: base + 60_000, Command: "omp investigate auth race condition"},
		102: {PPID: 1, Start: base + 60_000, Command: "omp refactor database migration layer"},
		103: {PPID: 1, Start: base + 60_000, Command: "omp audit websocket reconnect handler"},
		104: {PPID: 1, Start: base + 60_000, Command: "omp verify mobile sidebar tree layout"},
	}})
	sess := NewCoreSessions(CoreSessionsDeps{
		Home:   home,
		Claude: claude,
		Now:    func() float64 { return now },
	})

	writeOmp(base+1_000, "sess-main", "coordinate all four subagents", base+58_000, 0)
	writeOmp(base+60_500, "sess-c1", "investigate auth race condition", base+61_000, base+60_800)
	mainTerm := obj(
		"address", "t-main", "cwd", cwd, "state", "live",
		"labels", obj(SessionLabel, "omp:id:sess-main"),
		"foreground", obj("pid", 100.0, "name", "omp", "argv", []any{"omp"}, "cwd", cwd),
	)
	bootingC1 := obj(
		"address", "t-c1", "cwd", cwd, "parent", "t-main", "state", "live", "created_ms", base+60_000,
		"foreground", obj("pid", 101.0, "name", "bun", "argv", []any{"bun", "run", "omp"}, "cwd", cwd),
	)
	sess.FindSessions([]*jsonx.Object{mainTerm, bootingC1})
	if got, _ := labelOf(mainTerm, SessionLabel); got != "omp:id:sess-main" {
		t.Fatalf("main stole booting child session: got %q", got)
	}

	writeOmp(base+60_600, "sess-c2", "refactor database migration layer", base+61_500, base+61_000)
	writeOmp(base+60_700, "sess-c3", "audit websocket reconnect handler", base+62_000, base+61_100)
	writeOmp(base+60_800, "sess-c4", "verify mobile sidebar tree layout", base+62_500, base+61_200)
	mkChild := func(addr string, pid float64, prompt string) *jsonx.Object {
		return obj(
			"address", addr, "cwd", cwd, "parent", "t-main", "state", "live", "created_ms", base+60_000,
			"argv", []any{"omp", prompt},
			"foreground", obj("pid", pid, "name", "omp", "argv", []any{"omp"}, "cwd", cwd),
		)
	}
	c1 := mkChild("t-c1", 101, "investigate auth race condition")
	c2 := mkChild("t-c2", 102, "refactor database migration layer")
	c3 := mkChild("t-c3", 103, "audit websocket reconnect handler")
	c4 := mkChild("t-c4", 104, "verify mobile sidebar tree layout")
	now = base + 63_000
	sess.FindSessions([]*jsonx.Object{mainTerm, c1, c2, c3, c4})
	for _, want := range []struct {
		t    *jsonx.Object
		want string
	}{
		{mainTerm, "omp:id:sess-main"},
		{c1, "omp:id:sess-c1"},
		{c2, "omp:id:sess-c2"},
		{c3, "omp:id:sess-c3"},
		{c4, "omp:id:sess-c4"},
	} {
		if got, _ := labelOf(want.t, SessionLabel); got != want.want {
			t.Fatalf("%s session = %q, want %q", addressOf(want.t), got, want.want)
		}
	}

	// After all 4 children finish, main still stays on sess-main.
	now = base + 90_000
	finished := make([]*jsonx.Object, 0, 5)
	finished = append(finished, mainTerm)
	for _, c := range []*jsonx.Object{c1, c2, c3, c4} {
		fc := c.Clone()
		fc.Set("state", "finished")
		fc.Set("status_ms", base+85_000)
		finished = append(finished, fc)
	}
	sess.FindSessions(finished)
	if got, _ := labelOf(mainTerm, SessionLabel); got != "omp:id:sess-main" {
		t.Fatalf("main stole finished child session: got %q", got)
	}
}

func TestPaneExtrasGuardsSharedFolderOpencodeAndGrok(t *testing.T) {
	rawSnap := obj("panes", []any{
		obj("pane_id", "hc:m", "agent", "opencode", "cwd", "/work/proj"),
		obj("pane_id", "hc:c1", "agent", "opencode", "cwd", "/work/proj"),
		obj("pane_id", "hc:solo", "agent", "opencode", "cwd", "/work/other"),
	})
	src := NewPaneSources(PaneSourcesOptions{
		Home:        t.TempDir(),
		RawSnapshot: func() *jsonx.Object { return rawSnap },
		Now:         func() float64 { return 1_000_000 },
	})
	if !src.hasSharedFolderAgent("hc:m", "opencode", "/work/proj") {
		t.Fatal("expected shared folder opencode peer for hc:m")
	}
	if src.hasSharedFolderAgent("hc:solo", "opencode", "/work/other") {
		t.Fatal("hc:solo should not report shared folder peer")
	}
	ex := &PaneExtras{
		Asleep:            NewHerdrSleep("", nil),
		OpencodeSession:   func(string, float64) string { return "ses_latest" },
		SharedFolderAgent: src.hasSharedFolderAgent,
	}
	if got := ex.Extras("hc:m", obj("pane_id", "hc:m", "agent", "opencode", "cwd", "/work/proj")); got != nil {
		t.Fatalf("shared folder opencode should not receive fallback session: %v", got)
	}
	if got := ex.Extras("hc:solo", obj("pane_id", "hc:solo", "agent", "opencode", "cwd", "/work/other")); got == nil || routeField(got, "agent_session", "value") != "ses_latest" {
		t.Fatalf("solo opencode should receive fallback session: %v", got)
	}
}

func TestPaneSourcesOpencodeMultiPaneClaimAndTitleDisambiguation(t *testing.T) {
	home := t.TempDir()
	xdg := filepath.Join(home, "xdg")
	dbDir := filepath.Join(xdg, "opencode")
	if err := os.MkdirAll(dbDir, 0o755); err != nil {
		t.Fatal(err)
	}
	dbPath := filepath.Join(dbDir, "opencode.db")
	db, err := store.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`
		CREATE TABLE session_v2 (id text PRIMARY KEY, parent_id text, directory text NOT NULL, title text, time_updated integer NOT NULL, time_archived integer);
		INSERT INTO session_v2 VALUES ('ses_first', NULL, '/work/proj', 'Fix auth', 1000500, NULL);
	`); err != nil {
		t.Fatal(err)
	}
	db.Close()

	now := 1_000_000.0
	rawSnap := obj("panes", []any{
		obj("pane_id", "hc:p1", "agent", "opencode", "cwd", "/work/proj"),
	})
	src := NewPaneSources(PaneSourcesOptions{
		Home:        home,
		Sleep:       NewHerdrSleep("", nil),
		Getenv:      func(k string) string { if k == "XDG_DATA_HOME" { return xdg }; return "" },
		RawSnapshot: func() *jsonx.Object { return rawSnap },
		Now:         func() float64 { return now },
	})
	// Step 1: Solo pane claims ses_first.
	if got := src.Extras("hc:p1", obj("pane_id", "hc:p1", "agent", "opencode", "cwd", "/work/proj")); got == nil || routeField(got, "agent_session", "value") != "ses_first" {
		t.Fatalf("solo pane p1 should claim ses_first, got %v", got)
	}
	// Step 2: Second OpenCode pane opens later in the SAME folder; p1 must KEEP ses_first, p2 stays unset.
	now = 1_050_000
	p1Raw := obj("pane_id", "hc:p1", "agent", "opencode", "cwd", "/work/proj")
	p2Raw := obj("pane_id", "hc:p2", "agent", "opencode", "cwd", "/work/proj")
	rawSnap = obj("panes", []any{p1Raw, p2Raw})
	if got := src.Extras("hc:p1", p1Raw); got == nil || routeField(got, "agent_session", "value") != "ses_first" {
		t.Fatalf("existing pane p1 lost ses_first when p2 opened: %v", got)
	}
	if got := src.Extras("hc:p2", p2Raw); got != nil && routeField(got, "agent_session", "value") != nil {
		t.Fatalf("fresh pane p2 should not steal ses_first: %v", got)
	}
	// Step 3: p2 sends a message creating ses_second; p2 uniquely claims ses_second while p1 keeps ses_first.
	db, err = store.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO session_v2 VALUES ('ses_second', NULL, '/work/proj', 'Add tests', 1051000, NULL)`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	now = 1_052_000
	if got := src.Extras("hc:p1", p1Raw); got == nil || routeField(got, "agent_session", "value") != "ses_first" {
		t.Fatalf("p1 should still keep ses_first, got %v", got)
	}
	if got := src.Extras("hc:p2", p2Raw); got == nil || routeField(got, "agent_session", "value") != "ses_second" {
		t.Fatalf("p2 should claim ses_second, got %v", got)
	}
	// Step 4: Fresh restart with two simultaneous unsettled panes + OC | titles disambiguates both.
	p1Titled := obj("pane_id", "hc:r1", "agent", "opencode", "cwd", "/work/proj", "terminal_title_stripped", "OC | Fix auth")
	p2Titled := obj("pane_id", "hc:r2", "agent", "opencode", "cwd", "/work/proj", "terminal_title_stripped", "OC | Add tests")
	rawSnap2 := obj("panes", []any{p1Titled, p2Titled})
	src2 := NewPaneSources(PaneSourcesOptions{
		Home:        home,
		Sleep:       NewHerdrSleep("", nil),
		Getenv:      func(k string) string { if k == "XDG_DATA_HOME" { return xdg }; return "" },
		RawSnapshot: func() *jsonx.Object { return rawSnap2 },
		Now:         func() float64 { return 1_060_000 },
	})
	if got := src2.Extras("hc:r1", p1Titled); got == nil || routeField(got, "agent_session", "value") != "ses_first" {
		t.Fatalf("titled r1 should match ses_first, got %v", got)
	}
	if got := src2.Extras("hc:r2", p2Titled); got == nil || routeField(got, "agent_session", "value") != "ses_second" {
		t.Fatalf("titled r2 should match ses_second, got %v", got)
	}
	// Step 5: Two simultaneous unsettled panes WITHOUT titles still refuse to guess an ambiguous session.
	u1 := obj("pane_id", "hc:u1", "agent", "opencode", "cwd", "/work/proj")
	u2 := obj("pane_id", "hc:u2", "agent", "opencode", "cwd", "/work/proj")
	rawSnap3 := obj("panes", []any{u1, u2})
	src3 := NewPaneSources(PaneSourcesOptions{
		Home:        home,
		Sleep:       NewHerdrSleep("", nil),
		Getenv:      func(k string) string { if k == "XDG_DATA_HOME" { return xdg }; return "" },
		RawSnapshot: func() *jsonx.Object { return rawSnap3 },
		Now:         func() float64 { return 1_060_000 },
	})
	if got := src3.Extras("hc:u1", u1); got != nil && routeField(got, "agent_session", "value") != nil {
		t.Fatalf("ambiguous untitled u1 should not guess a session, got %v", got)
	}
	if got := src3.Extras("hc:u2", u2); got != nil && routeField(got, "agent_session", "value") != nil {
		t.Fatalf("ambiguous untitled u2 should not guess a session, got %v", got)
	}
}

func TestChatStreamDetectsInodeReplacementAndPathMove(t *testing.T) {
	home := t.TempDir()
	claudeDir := filepath.Join(home, ".claude")
	projDir := filepath.Join(claudeDir, "projects", "-work-proj")
	if err := os.MkdirAll(projDir, 0o755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(projDir, "11111111-1111-1111-1111-111111111111.jsonl")
	line1 := `{"type":"user","uuid":"u1","timestamp":"2026-12-01T10:00:00.000Z","message":{"role":"user","content":"hello"}}` + "\n"
	if err := os.WriteFile(file, []byte(line1), 0o644); err != nil {
		t.Fatal(err)
	}
	snap := obj(
		"panes", []any{
			obj(
				"pane_id", "p1", "tab_id", "t1", "workspace_id", "w1",
				"agent", "claude", "cwd", "/work/proj",
				"agent_session", obj("agent", "claude", "kind", "id", "value", "11111111-1111-1111-1111-111111111111"),
			),
		},
	)
	g := newChatRig(t, home, []string{claudeDir}, snap)
	var msgs []*jsonx.Object
	cs, closed := g.s.OpenChatStream("p1", "0", func(m *jsonx.Object) { msgs = append(msgs, m) })
	if closed != nil {
		t.Fatalf("open failed: %+v", closed)
	}
	defer cs.Stop()
	if c := cs.Tick(); c != nil {
		t.Fatalf("first tick closed unexpectedly: %+v", c)
	}

	// Atomically replace the file with a LARGER file (different inode, >= offset bytes).
	tmp := file + ".tmp"
	replacement := line1 + `{"type":"assistant","uuid":"a1","timestamp":"2026-12-01T10:00:05.000Z","message":{"role":"assistant","content":[{"type":"text","text":"replaced file content longer than before"}]}}` + "\n"
	if err := os.WriteFile(tmp, []byte(replacement), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(tmp, file); err != nil {
		t.Fatal(err)
	}
	c := cs.Tick()
	if c == nil || c.Reason != "transcript replaced" {
		t.Fatalf("expected transcript replaced close on inode change, got %+v", c)
	}
	if len(msgs) == 0 || msgs[len(msgs)-1].Val("type") != "session_changed" {
		t.Fatalf("expected session_changed message on inode change, got %+v", msgs)
	}

	// Also verify CodexSessionFinder lastWritten refuses unnamed finished child rollout.
	base := float64(time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC).UnixMilli())
	f := herdrtranscript.NewCodexSessionFinder(herdrtranscript.CodexSessionFinderDeps{
		Home: home,
		Now:  func() float64 { return base + 120_000 },
		Processes: func() ([]herdrtranscript.CodexProcess, error) {
			return nil, nil
		},
		Threads: func() ([]herdrtranscript.CodexThread, error) { return nil, nil },
		Homes:   func() []string { return []string{"/codex"} },
		Files: &herdrtranscript.RolloutFiles{
			Join: func(parts ...string) string { return filepath.Join(parts...) },
			List: func(dir string) []string {
				switch filepath.ToSlash(dir) {
				case "/codex/sessions":
					return []string{"2026"}
				case "/codex/sessions/2026":
					return []string{"12"}
				case "/codex/sessions/2026/12":
					return []string{"01"}
				case "/codex/sessions/2026/12/01":
					return []string{"rollout-main.jsonl", "rollout-c1.jsonl"}
				}
				return nil
			},
			Stat: func(p string) (herdrtranscript.RolloutStat, bool) {
				switch filepath.Base(p) {
				case "rollout-main.jsonl":
					return herdrtranscript.RolloutStat{MtimeMs: base + 65_000, Size: 100}, true
				case "rollout-c1.jsonl":
					return herdrtranscript.RolloutStat{MtimeMs: base + 115_000, Size: 100}, true
				}
				return herdrtranscript.RolloutStat{}, false
			},
			Meta: func(p string) (*herdrtranscript.Rollout, bool) {
				switch filepath.Base(p) {
				case "rollout-main.jsonl":
					return &herdrtranscript.Rollout{ID: "th-main", Cwd: "/work/proj", Started: base + 1_000, TUI: true}, false
				case "rollout-c1.jsonl":
					return &herdrtranscript.Rollout{ID: "th-c1", Cwd: "/work/proj", Started: base + 60_000, TUI: true}, false
				}
				return nil, false
			},
		},
	})
	found := f.Find([]herdrtranscript.CodexPane{
		{PaneID: "hc:main", Cwd: "/work/proj", Agent: "codex", Session: &herdrtranscript.CodexPaneSession{Agent: "codex", Value: "th-main"}, Status: "working"},
		{PaneID: "hc:c1", Cwd: "/work/proj", Agent: "codex", Status: "done"},
		{PaneID: "hc:c2", Cwd: "/work/proj", Agent: "codex", Status: "idle"},
	}, nil, nil, nil)
	for _, n := range found {
		if n.PaneID == "hc:main" {
			t.Fatalf("main Codex stole child rollout: %+v", n)
		}
	}
}

// A Grok lead and the Grok thread it starts share a folder (its worktree):
// the lead keeps the session it had, the thread gets the one it begins, and
// neither chat says Alma can't tell which Grok session it is (X: @lingran7031).
func TestPaneSourcesGrokLeadAndThreadInOneFolder(t *testing.T) {
	home := t.TempDir()
	cwd := "/work/extreme-bandicoot"
	if runtime.GOOS == "windows" {
		cwd = `D:\workspaces\alma\extreme-bandicoot`
	}
	proj := filepath.Join(home, ".grok", "sessions", url.QueryEscape(cwd))
	write := func(id string, at float64) {
		d := filepath.Join(proj, id)
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
		f := filepath.Join(d, "chat_history.jsonl")
		if err := os.WriteFile(f, []byte("{}\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		m := time.UnixMilli(int64(at))
		if err := os.Chtimes(f, m, m); err != nil {
			t.Fatal(err)
		}
	}
	const s1 = "11111111-1111-4111-8111-111111111111"
	const s2 = "22222222-2222-4222-8222-222222222222"
	now := 1_000_000_000.0
	lead := obj("pane_id", "hc:lead", "agent", "grok", "cwd", cwd)
	rev := obj("pane_id", "hc:rev", "agent", "grok", "cwd", cwd)
	rawSnap := obj("panes", []any{lead})
	src := NewPaneSources(PaneSourcesOptions{
		Home:        home,
		Sleep:       NewHerdrSleep("", nil),
		Getenv:      func(string) string { return "" },
		RawSnapshot: func() *jsonx.Object { return rawSnap },
		Now:         func() float64 { return now },
	})
	session := func(id string, p *jsonx.Object) any {
		got := src.Extras(id, p)
		if got == nil {
			return nil
		}
		return routeField(got, "agent_session", "value")
	}
	// The lead, alone, has its session.
	now += 100_000
	if got := session("hc:lead", lead); got != nil {
		t.Fatalf("lead before Grok wrote: %v", got)
	}
	write(s1, now+1_000)
	now += 3_000
	if got := session("hc:lead", lead); got != s1 {
		t.Fatalf("lead alone = %v, want %s", got, s1)
	}
	// It starts a Grok thread in its folder; the lead goes on writing.
	now += 100_000
	rawSnap = obj("panes", []any{lead, rev})
	write(s1, now-500)
	if got := session("hc:lead", lead); got != s1 {
		t.Fatalf("lead with a Grok thread beside it = %v, want %s", got, s1)
	}
	if got := session("hc:rev", rev); got != nil {
		t.Fatalf("thread before its Grok wrote = %v, want none (not the lead's)", got)
	}
	// The thread's Grok begins its own session.
	write(s2, now+1_000)
	now += 3_000
	if got := session("hc:rev", rev); got != s2 {
		t.Fatalf("thread = %v, want %s", got, s2)
	}
	write(s1, now)
	now += 3_000
	if got := session("hc:lead", lead); got != s1 {
		t.Fatalf("lead after the thread began = %v, want %s", got, s1)
	}
	if got := session("hc:rev", rev); got != s2 {
		t.Fatalf("thread after the lead wrote = %v, want %s", got, s2)
	}
}
