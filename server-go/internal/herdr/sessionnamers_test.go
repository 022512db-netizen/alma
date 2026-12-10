package herdr

import (
	"errors"
	"os"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/herdrtranscript"
	"github.com/yetone/alma/server-go/internal/jsonx"
)

// TestSessionNamersGolden: the hub listener's session namers (index.ts
// nameCodexSessions, nameClaudeSessions with lookForClaudeSessions,
// namePiSessions) and their Go port hand the finders the same panes and
// tell herdr the same sessions, for every case in
// testdata/sessionnamers-cases.json (sessionnamers.golden.test.ts writes
// the golden).
func TestSessionNamersGolden(t *testing.T) {
	raw, err := os.ReadFile("testdata/sessionnamers-cases.json")
	if err != nil {
		t.Fatal(err)
	}
	doc, err := jsonx.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	cases := asList(ccGet(doc, "cases"))
	goldenRaw, err := os.ReadFile("testdata/sessionnamers-golden.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	golden := strings.Split(strings.TrimSuffix(string(goldenRaw), "\n"), "\n")
	if len(golden) != len(cases) {
		t.Fatalf("golden has %d lines, cases %d", len(golden), len(cases))
	}
	for i, cv := range cases {
		c := objOf(cv)
		got := jsonx.MarshalString(obj("name", c.Val("name"), "out", runSessionNamersCase(t, c)))
		if got != golden[i] {
			t.Errorf("case %d %v:\n go: %s\n ts: %s", i, c.Val("name"), got, golden[i])
		}
	}
}

func namedOf(v any) []herdrtranscript.Named {
	out := []herdrtranscript.Named{}
	for _, r := range asAnyList(v) {
		a := asAnyList(r)
		out = append(out, herdrtranscript.Named{PaneID: jsonx.ToString(a[0]), SessionID: jsonx.ToString(a[1])})
	}
	return out
}

func unnamedView(id, agent, cwd, fg, session string) any {
	return []any{id, agent, cwd, fg, session}
}

func runSessionNamersCase(t *testing.T, c *jsonx.Object) any {
	clock := 1_000_000_000_000.0
	calls := []any{}
	rec := func(r ...any) { calls = append(calls, r) }
	answer := crAnswerer(c.Val("answers"))
	report := crAnswerer(c.Val("report"))
	seen := map[string]float64{}
	addSeen := func(v any) {
		if o := objOf(v); o != nil {
			for _, k := range o.Keys() {
				seen[k], _ = o.Val(k).(float64)
			}
		}
	}
	addSeen(c.Val("seen"))
	var queue []func()
	drain := func() {
		for len(queue) > 0 {
			f := queue[0]
			queue = queue[1:]
			f()
		}
	}
	var timers []psTimer
	tclock, seq := 0.0, 0
	after := func(ms float64, f func()) func() {
		seq++
		stopped := new(bool)
		timers = append(timers, psTimer{due: tclock + ms, seq: seq, f: f, stopped: stopped})
		return func() { *stopped = true }
	}
	n := NewSessionNamers(SessionNamersOptions{
		Call: func(method string, params any, timeout time.Duration) (any, error) {
			rec(method, params, float64(timeout.Milliseconds()))
			res, err := report(jsonx.ToString(routeField(params, "pane_id")))
			var re *RPCError
			if errors.As(err, &re) {
				return nil, errors.New(re.Message)
			}
			return res, err
		},
		Codex: func(panes []herdrtranscript.CodexPane, mayRename, hooked func(string) bool) []herdrtranscript.Named {
			view := []any{}
			for _, p := range panes {
				var s any
				if p.Session != nil {
					s = []any{p.Session.Agent, p.Session.Value}
				}
				view = append(view, []any{p.PaneID, p.Cwd, p.Agent, s, p.Status, mayRename(p.PaneID), hooked(p.PaneID)})
			}
			rec("codex", view)
			a, _ := answer("codex")
			return namedOf(a)
		},
		Claude: func(panes []herdrtranscript.UnnamedPane, done func([]herdrtranscript.Named, error)) {
			view := []any{}
			for _, p := range panes {
				view = append(view, unnamedView(p.PaneID, p.Agent, p.Cwd, p.ForegroundCwd, p.Session))
			}
			rec("claude", view)
			a, err := answer("claude")
			if err != nil {
				done(nil, err)
				return
			}
			if ms, ok := ccGet(a, "$after").(float64); ok {
				found := namedOf(ccGet(a, "value"))
				after(ms, func() { queue = append(queue, func() { done(found, nil) }) })
				return
			}
			done(namedOf(a), nil)
		},
		Pi: func(panes []herdrtranscript.UnnamedPiPane, at float64) []herdrtranscript.PiFound {
			view := []any{}
			for _, p := range panes {
				view = append(view, append(unnamedView(p.PaneID, p.Agent, p.Cwd, p.ForegroundCwd, p.Session).([]any), p.AlmaNamed))
			}
			rec("pi", view, at)
			a, _ := answer("pi")
			out := []herdrtranscript.PiFound{}
			for _, r := range asAnyList(a) {
				l := asAnyList(r)
				out = append(out, herdrtranscript.PiFound{PaneID: jsonx.ToString(l[0]), SessionID: jsonx.ToString(l[1]), Agent: jsonx.ToString(l[2])})
			}
			return out
		},
		PiSeenAt: func(id string) (float64, bool) {
			at, ok := seen[id]
			return at, ok
		},
		Now:   func() float64 { return clock },
		Spawn: func(f func()) { queue = append(queue, f) },
		After: after,
	})

	steps := []any{}
	for _, st := range asList(c.Val("steps")) {
		so := objOf(st)
		if v, ok := so.Val("now").(float64); ok {
			clock = v
			continue
		}
		if so.Has("seen") {
			addSeen(so.Val("seen"))
			continue
		}
		calls = []any{}
		switch {
		case so.Has("snap"):
			n.Snapshot(so.Val("snap"))
		case so.Has("advance"):
			target := tclock + so.Val("advance").(float64)
			for {
				sort.SliceStable(timers, func(i, j int) bool {
					if timers[i].due != timers[j].due {
						return timers[i].due < timers[j].due
					}
					return timers[i].seq < timers[j].seq
				})
				if len(timers) == 0 || timers[0].due > target {
					break
				}
				next := timers[0]
				timers = timers[1:]
				if *next.stopped {
					continue
				}
				tclock = next.due
				next.f()
			}
			tclock = target
		default:
			t.Fatalf("unknown step %s", jsonx.MarshalString(st))
		}
		drain()
		sorted := []string{}
		for _, cl := range calls {
			sorted = append(sorted, jsonx.MarshalString(cl))
		}
		sort.Strings(sorted)
		list := []any{}
		for _, s := range sorted {
			list = append(list, s)
		}
		named, seqs := []any{}, []any{}
		for _, k := range snKeys(n.namedPi) {
			named = append(named, []any{k, n.namedPi[k]})
		}
		for _, k := range snKeys(n.piSeq) {
			seqs = append(seqs, []any{k, n.piSeq[k]})
		}
		look := obj("running", n.claudeRunning, "again", n.claudeAgain, "timer", n.claudeTimer != nil)
		step := obj("calls", list, "namedPi", named, "piSeq", seqs, "claudeLook", look)
		frozen, err := jsonx.Parse([]byte(jsonx.MarshalString(step)))
		if err != nil {
			t.Fatal(err)
		}
		steps = append(steps, frozen)
	}
	return obj("steps", steps)
}

func snKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// TestSessionNamersMirrorsNode: the lines of index.ts this port follows
// are still there (a change to them is a change to port).
func TestSessionNamersMirrorsNode(t *testing.T) {
	src := readNodeSource(t, "index.ts")
	for _, want := range []string{
		".filter(p => !isCoreId(p.pane_id) || p.agent_session?.value);",
		"const old = (id: string) => !isCoreId(id);",
		"for (const { paneId, sessionId } of this.codexSessions.find(panes, old, old)) {",
		"const params = { pane_id: paneId, source: 'herdr:codex', agent: 'codex', seq: Date.now() * 1_000_000, agent_session_id: sessionId };",
		"this.claudePanes = ((snapshot as { panes?: PaneSession[] } | null)?.panes ?? []).filter(p => !isCoreId(p.pane_id));",
		"if (!this.claudePanes.some(p => p.agent === 'claude')) return;",
		".call('pane.report_agent_session', claudeSessionReport(paneId, sessionId), 2_000)",
		"look.timer = setTimeout(() => void this.lookForClaudeSessions(), 10_000);",
		"isPiAgent(p.agent) && p.agent_session?.value && this.namedPi.get(p.pane_id) === p.agent_session.value",
		"? { ...p, agent_session: null, alma_named: p.agent_session.value }",
		"if (!panes.some(p => p.pane_id === id && isPiAgent(p.agent))) {",
		"if (this.namedPi.get(paneId) === sessionId) continue;",
		"const seq = piReportSeq(this.piSessions.seenAt(paneId) ?? Date.now(), this.piSeq.get(paneId));",
		"this.nameCodexSessions(message.snapshot);",
		"this.nameClaudeSessions(message.snapshot);",
		"this.namePiSessions(message.snapshot);",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("index.ts no longer has %q", want)
		}
	}
}
