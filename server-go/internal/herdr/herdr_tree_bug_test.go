package herdr

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/herdrtranscript"
	"github.com/yetone/alma/server-go/internal/jsonx"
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
