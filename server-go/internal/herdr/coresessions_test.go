package herdr

import (
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/herdrtranscript"
	"github.com/yetone/alma/server-go/internal/jsonx"
)

// TestCoreSessionsGolden runs testdata/coresessions-cases.json the way
// electron/herdr/coresessions.golden.test.ts runs it through
// HerdrCoreSource, and compares the output to its golden, byte for byte.
func TestCoreSessionsGolden(t *testing.T) {
	raw, err := os.ReadFile("testdata/coresessions-cases.json")
	if err != nil {
		t.Fatal(err)
	}
	doc, err := jsonx.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	cases := asList(ccGet(doc, "cases"))
	goldenRaw, err := os.ReadFile("testdata/coresessions-golden.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	golden := strings.Split(strings.TrimSuffix(string(goldenRaw), "\n"), "\n")
	if len(golden) != len(cases) {
		t.Fatalf("golden has %d lines, cases %d", len(golden), len(cases))
	}
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for i, raw := range cases {
		dir := filepath.Join(root, "c"+strconv.Itoa(i))
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		line := jsonx.NewObject()
		line.Set("name", ccGet(raw, "name"))
		line.Set("out", cssRun(t, dir, ccFill(raw, dir)))
		esc := strings.Trim(jsonx.MarshalString(dir), `"`)
		got := strings.ReplaceAll(jsonx.MarshalString(line), esc, "@DIR@")
		if got != golden[i] {
			t.Errorf("case %d:\n go: %s\n ts: %s", i, got, golden[i])
		}
	}
}

func csNull(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func csPid(f float64) any {
	if f == 0 {
		return nil
	}
	return f
}

func csArgv(a []string) any {
	if a == nil {
		return nil
	}
	out := make([]any, len(a))
	for i, s := range a {
		out[i] = s
	}
	return out
}

func csPanes(panes []herdrtranscript.CodexPane) []any {
	out := []any{}
	for _, p := range panes {
		var session any
		if p.Session != nil {
			session = []any{p.Session.Agent, p.Session.Value}
		}
		out = append(out, []any{p.PaneID, csNull(p.Cwd), csNull(p.Agent), session, csNull(p.Status)})
	}
	return out
}

func csHeld(held map[string]bool) []any {
	keys := make([]string, 0, len(held))
	for k := range held {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := []any{}
	for _, k := range keys {
		out = append(out, k)
	}
	return out
}

type csCodex struct {
	answer func() any
	calls  *[]any
}

func (c csCodex) Find(panes []herdrtranscript.CodexPane, _, _ func(string) bool, held map[string]bool) []herdrtranscript.Named {
	*c.calls = append(*c.calls, []any{"codex", "", csPanes(panes), csHeld(held)})
	var out []herdrtranscript.Named
	for _, f := range asList(c.answer()) {
		l := asList(f)
		out = append(out, herdrtranscript.Named{PaneID: ccStr(l[0]), SessionID: ccStr(l[1])})
	}
	return out
}

type csMachine struct {
	name  string
	spec  func() any
	calls *[]any
}

func (m csMachine) Looked() bool { return ccGet(m.spec(), "looked") == true }

func (m csMachine) CodexFind(panes []herdrtranscript.CodexPane, held map[string]bool) []herdrtranscript.Named {
	*m.calls = append(*m.calls, []any{"codex", m.name, csPanes(panes), csHeld(held)})
	var out []herdrtranscript.Named
	for _, f := range asList(ccGet(m.spec(), "codex")) {
		l := asList(f)
		out = append(out, herdrtranscript.Named{PaneID: ccStr(l[0]), SessionID: ccStr(l[1])})
	}
	return out
}

func (m csMachine) PiFind(panes []RemotePiPane, heldBy func(kind, id string) (string, bool)) []PiFound {
	probes := []any{}
	for _, p := range asList(ccGet(m.spec(), "probes")) {
		l := asList(p)
		if a, ok := heldBy(ccStr(l[0]), ccStr(l[1])); ok {
			probes = append(probes, a)
		} else {
			probes = append(probes, nil)
		}
	}
	ps := []any{}
	for _, p := range panes {
		ps = append(ps, []any{p.PaneID, csNull(p.Agent), csNull(p.Cwd), csPid(p.Pid), csArgv(p.Argv), csNull(p.Session), csNull(p.Launched), csNull(p.Ext)})
	}
	*m.calls = append(*m.calls, []any{"pi", m.name, ps, probes})
	var out []PiFound
	for _, f := range asList(ccGet(m.spec(), "pi")) {
		l := asList(f)
		pf := PiFound{PaneID: ccStr(l[0]), Value: ccStr(l[1])}
		if len(l) > 2 {
			pf.By = ccStr(l[2])
		}
		out = append(out, pf)
	}
	return out
}

func (m csMachine) PiSession(pid float64, local string) string {
	return ccStr(ccGet(ccGet(m.spec(), "piSessions"), jsonx.FormatNumber(pid)+"|"+local))
}

func (m csMachine) ClaudeSession(pid float64) (ClaudeRemoteSession, bool) {
	id := ccStr(ccGet(ccGet(m.spec(), "claude"), jsonx.FormatNumber(pid)))
	return ClaudeRemoteSession{ID: id}, id != ""
}

func (m csMachine) AgySession(address string) string {
	return ccStr(ccGet(ccGet(m.spec(), "agy"), address))
}

func cssRun(t *testing.T, dir string, c any) any {
	ccWrite(t, dir, ccGet(c, "files"), ccGet(c, "mtimes"))
	var step any
	screens := map[string]string{}
	var reads, claudeReads []string
	var labels, calls []any
	var asks []float64
	var newAsks []any
	dead := func(pid float64) bool {
		for _, d := range asList(ccGet(step, "dead")) {
			if ccNum(d) == pid {
				return true
			}
		}
		return false
	}
	label := func(address string, l *jsonx.Object) { labels = append(labels, []any{address, l}) }
	now := func() float64 { return ccNum(ccGet(step, "now")) }
	windows := ccGet(c, "windows") == true
	cc := NewCoreClaude(CoreClaudeDeps{
		Home:         dir,
		Windows:      windows,
		ConfigDirs:   func() []string { return []string{} },
		AskProcesses: func() {},
		ReadScreen: func(address string) {
			reads = append(reads, address)
			claudeReads = append(claudeReads, address)
		},
		Label: label,
		Alive: func(pid int) bool { return !dead(float64(pid)) },
		Now:   now,
	})
	var machines []NamedMachine
	for _, n := range asList(ccGet(c, "machines")) {
		name := ccStr(n)
		machines = append(machines, NamedMachine{Name: name, Machine: csMachine{
			name:  name,
			spec:  func() any { return ccGet(ccGet(step, "machines"), name) },
			calls: &calls,
		}})
	}
	s := NewCoreSessions(CoreSessionsDeps{
		Home:     dir,
		Windows:  windows,
		Claude:   cc,
		Codex:    csCodex{answer: func() any { return ccGet(step, "codex") }, calls: &calls},
		Machines: func() []NamedMachine { return machines },
		ReadPiScreen: func(address string) {
			reads = append(reads, address)
		},
		AskStart: func(pid float64) {
			asks = append(asks, pid)
			newAsks = append(newAsks, pid)
		},
		Label:    label,
		PidAlive: func(pid float64) bool { return !dead(pid) },
		Now:      now,
	})
	out := []any{}
	for _, st := range asList(ccGet(c, "steps")) {
		step = st
		if v := ccGet(st, "ps"); v != nil {
			cc.SetProcesses(ccProcesses(v))
		}
		sc := ccGet(st, "screens")
		for _, a := range ccKeys(sc) {
			screens[a] = ccStr(ccGet(sc, a))
		}
		reads, claudeReads, labels, calls, newAsks = []string{}, nil, []any{}, []any{}, []any{}
		for _, rel := range asList(ccGet(st, "remove")) {
			os.Remove(filepath.Join(dir, ccStr(rel)))
		}
		ccWrite(t, dir, ccGet(st, "files"), ccGet(st, "mtimes"))
		for _, l := range asList(ccGet(st, "launch")) {
			x := asList(l)
			s.Launched(ccStr(x[0]), ccStr(x[1]), ccNum(x[2]))
		}
		var terminals []*jsonx.Object
		for _, x := range asList(ccGet(st, "terminals")) {
			terminals = append(terminals, x.(*jsonx.Object))
		}
		s.FindSessions(terminals)
		each := []any{}
		for _, term := range terminals {
			agent := cc.AgentOf(term)
			o := jsonx.NewObject()
			o.Set("address", addressOf(term))
			o.Set("agent", csNull(agent))
			if sess := s.SessionOf(term, agent); sess != nil {
				o.Set("session", sess)
			} else {
				o.Set("session", nil)
			}
			o.Set("labels", term.Val("labels"))
			each = append(each, o)
		}
		// Node's answers come after the look, as the promises settle.
		claude := map[string]bool{}
		for _, a := range claudeReads {
			claude[a] = true
			if screens[a] != "throw" {
				cc.ScreenRead(a, screens[a])
			}
		}
		for _, a := range reads {
			if !claude[a] && screens[a] != "throw" {
				s.PiScreenRead(a, screens[a])
			}
		}
		for _, ans := range asList(ccGet(st, "ages")) {
			l := asList(ans)
			if len(asks) == 0 {
				break
			}
			pid := asks[0]
			asks = asks[1:]
			s.PiStartAnswer(pid, ccStr(l[0]), l[1] == true)
		}
		o := jsonx.NewObject()
		o.Set("reads", reads)
		o.Set("labels", labels)
		o.Set("asks", newAsks)
		o.Set("calls", calls)
		o.Set("terminals", each)
		s.mu.Lock()
		o.Set("pi", ccSorted(s.pi, func(v float64) any { return v }))
		starts := map[string]optNum{}
		for k, v := range s.piStarts {
			starts[jsonx.FormatNumber(k)] = v
		}
		o.Set("starts", ccSorted(starts, func(v optNum) any {
			if !v.ok {
				return nil
			}
			return v.v
		}))
		var pending []float64
		for k := range s.piStartsPending {
			pending = append(pending, k)
		}
		sort.Float64s(pending)
		pl := []any{}
		for _, p := range pending {
			pl = append(pl, p)
		}
		o.Set("pending", pl)
		o.Set("screens", ccSorted(s.piScreens, func(v *piScreen) any {
			var since any
			if v.since.ok {
				since = v.since.v
			}
			return []any{v.at, v.fresh, since}
		}))
		o.Set("left", ccSorted(s.piLeft, func(v piLeftAt) any { return []any{csPid(v.pid), v.id, v.from} }))
		o.Set("prev", ccSorted(s.piPrev, func(v piPrevAt) any { return []any{csPid(v.pid), v.id} }))
		o.Set("launched", ccSorted(s.piLaunched, func(v *piLaunch) any {
			return []any{v.id, v.at, csPid(v.shell), csPid(v.pid), v.held}
		}))
		if s.piWatchFrom.ok {
			o.Set("watchFrom", s.piWatchFrom.v)
		} else {
			o.Set("watchFrom", nil)
		}
		o.Set("holders", ccSorted(s.piHolders, func(v string) any { return v }))
		s.mu.Unlock()
		out = append(out, o)
	}
	return out
}

func TestLaunchedPiSession(t *testing.T) {
	for _, c := range []struct {
		kind string
		args []string
		want string
	}{
		{"pi", []string{"--session", "/a/b/2001-09-09T01-46-40-000Z_abc.jsonl"}, "abc"},
		{"pi", []string{"--model", "x", "--session=sess-1"}, "sess-1"},
		{"pi", []string{"--session"}, ""},
		{"pi", []string{"--session", "--other"}, ""},
		{"pi", []string{"--resume", "r1"}, ""},
		{"omp", []string{"--resume", `C:\s\2001-09-09T01-46-40-000Z_w.jsonl`}, "w"},
		{"omp", []string{"--resume="}, ""},
	} {
		if got := LaunchedPiSession(c.kind, c.args); got != c.want {
			t.Errorf("%s %q = %q, want %q", c.kind, c.args, got, c.want)
		}
	}
}

// TestCoreSessionsMirrorsNode: the parts of core-source.ts this port follows.
func TestCoreSessionsMirrorsNode(t *testing.T) {
	src := readNodeSource(t, "core-source.ts")
	for _, want := range []string{
		"const FOUND_BY_LABEL = 'alma.session.by';",
		"const FOUND_BY = 'codex-3';",
		"const PI_LAUNCH_MS = 60_000;",
		"if (entry && entry.at > now - 2_000) return;",
		"const script = `[int64]((Get-Date) - (Get-Process -Id ${pid} -ErrorAction Stop).StartTime).TotalMilliseconds`;",
		"execFile('ps', ['-o', 'etime=', '-p', String(pid)], { timeout: 2_000 }, (err, out) => {",
		"const unchecked = agent === 'codex' && t.labels?.[FOUND_BY_LABEL] !== FOUND_BY;",
		"const known = start ?? (this.piWatchFrom !== null && seen > this.piWatchFrom ? seen - 60_000 : null);",
		"if (start - PI_START_SLACK_MS <= at && at <= start + PI_BOOT_MS && (!owner || start > owner.start)) owner = { pane_id: q.pane_id, start };",
		"? piSessionIn(this.home, p.cwd!, Math.max(began - 60_000, left.from + 1), notOwn, alone, left.from + 1, kind)",
		"if (by === undefined && t?.labels?.[FOUND_BY_LABEL]?.startsWith('pi-ext:')) labels[FOUND_BY_LABEL] = '';",
		"const flags = kind === 'omp' ? ['--session', '--resume'] : ['--session'];",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("core-source.ts changed: %q gone", want)
		}
	}
}
