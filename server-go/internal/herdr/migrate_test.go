package herdr

import (
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// migKeys is the golden's keysOf: the method and the id it names, else the
// method alone.
func migKeys(method string, params any) []string {
	for _, k := range []string{"pane_id", "tab_id", "workspace_id", "label"} {
		if v := ccGet(params, k); v != nil {
			return []string{method + " " + jsonx.ToString(v), method}
		}
	}
	return []string{method}
}

// migAnswerer is the golden's answerer over the case's calls table.
func migAnswerer(table *jsonx.Object) func(method string, params any) (any, error) {
	turns := map[string]int{}
	return func(method string, params any) (any, error) {
		key := ""
		for _, k := range migKeys(method, params) {
			if table != nil && table.Val(k) != nil {
				key = k
				break
			}
		}
		if key == "" {
			return obj("ok", true), nil
		}
		a := table.Val(key)
		if seq := asList(ccGet(a, "$seq")); seq != nil {
			n := turns[key]
			turns[key] = n + 1
			if n > len(seq)-1 {
				n = len(seq) - 1
			}
			a = seq[n]
		}
		if th := objOf(ccGet(a, "$throw")); th != nil {
			msg, _ := th.Val("message").(string)
			if code, ok := th.Val("code").(string); ok && code != "" {
				return nil, &RPCError{Code: code, Message: msg}
			}
			return nil, errors.New(msg)
		}
		return a, nil
	}
}

func planFromJS(v any) []MoveWorkspace {
	out := []MoveWorkspace{}
	for _, w := range objsIn(v) {
		mw := MoveWorkspace{WorkspaceID: strVal(w, "workspace_id"), Label: strVal(w, "label")}
		for _, p := range objsIn(w.Val("panes")) {
			mw.Panes = append(mw.Panes, MovePane{
				PaneID: strVal(p, "pane_id"), TabID: strVal(p, "tab_id"), WorkspaceID: strVal(p, "workspace_id"),
				TabLabel: strVal(p, "tab_label"), Title: strVal(p, "title"),
				Agent: strVal(p, "agent"), Status: strVal(p, "status"), Session: strVal(p, "session"), Cwd: strVal(p, "cwd"),
				Sleeping: jsonx.Truthy(p.Val("sleeping")), Split: jsonx.Truthy(p.Val("split")),
			})
		}
		out = append(out, mw)
	}
	return out
}

// planOpts: a case's `core` plans Herdr Core's panes, `only` keeps those listed.
func planOpts(c *jsonx.Object) (bool, map[string]bool) {
	var only map[string]bool
	if c.Has("only") {
		only = map[string]bool{}
		for _, id := range stringsIn(c.Val("only")) {
			only[id] = true
		}
	}
	return jsonx.Truthy(c.Val("core")), only
}

func runMigrateCase(c *jsonx.Object) any {
	snaps := asList(c.Val("snaps"))
	at := 0
	events := []any{}
	answer := migAnswerer(objOf(c.Val("calls")))
	d := MigrateDeps{
		AgentDeps: AgentDeps{
			Call: func(method string, params any, _ time.Duration) (any, error) {
				events = append(events, []any{"call", method, params})
				return answer(method, params)
			},
			Pause: func(ms int) { events = append(events, []any{"sleep", float64(ms)}) },
			// Recorded only: no process is signalled.
			Kill: func(pid float64, sig string) { events = append(events, []any{"kill", pid, sig}) },
		},
		Log:      func(msg string) { events = append(events, []any{"log", msg}) },
		RandHex:  func() string { return "8" }, // (0.5).toString(16).slice(2, 10)
		Now:      func() float64 { return 1_000_000_000_000 },
		Snapshot: func() any { return snaps[at] },
		Kick: func() {
			events = append(events, []any{"kick"})
			if at+1 < len(snaps) {
				at++
			}
		},
		Asleep: func(id string) (PaneLaunch, bool) {
			events = append(events, []any{"asleep", id})
			l := objOf(ccGet(c.Val("asleep"), id))
			if l == nil {
				return PaneLaunch{}, false
			}
			return PaneLaunch{Agent: strVal(l, "agent"), Session: strVal(l, "session"), Flags: stringsIn(l.Val("flags")), Cwd: strVal(l, "cwd")}, true
		},
		ForgetAsleep: func(id string) { events = append(events, []any{"forget", id}) },
		Background: func(id string) ([]string, error) {
			events = append(events, []any{"background", id})
			b := ccGet(c.Val("background"), id)
			if th := objOf(ccGet(b, "$throw")); th != nil {
				return nil, errors.New(strVal(th, "message"))
			}
			return stringsIn(b), nil
		},
		Holding:  func(id string, on bool) { events = append(events, []any{"holding", id, on}) },
		Moved:    func(m MigrateMoved) { events = append(events, []any{"moved", m.JS()}) },
		Progress: func(s MigrateState) { events = append(events, []any{"progress", s.JS()}) },
	}
	var plan []MoveWorkspace
	if c.Has("plan") {
		plan = planFromJS(c.Val("plan"))
	} else {
		core, only := planOpts(c)
		plan = MigrationPlanOf(snaps[0], core, only)
	}
	to := "hc"
	if c.Has("to") {
		to = strVal(c, "to")
	}
	state := MigrateTo(d, plan, to)
	return obj("state", state.JS(), "events", events)
}

func runMigrateGoldenCase(c *jsonx.Object) any {
	if c.Has("plan") && !c.Has("snaps") {
		snap := c.Val("plan")
		core, only := planOpts(c)
		return obj("plan", PlanJS(MigrationPlanOf(snap, core, only)), "count", float64(LegacyCount(snap)))
	}
	if s := objOf(c.Val("settled")); s != nil {
		la := objOf(s.Val("lastActive"))
		inUse := map[string]bool{}
		for _, id := range stringsIn(s.Val("inUse")) {
			inUse[id] = true
		}
		gaveUp := map[string]bool{}
		for _, id := range stringsIn(s.Val("gaveUp")) {
			gaveUp[id] = true
		}
		last := func(id string) float64 {
			f, _ := ccGet(la, id).(float64)
			return f
		}
		return PlanJS(SettledPlan(MigrationPlan(s.Val("snapshot")), jsonx.ToNumber(s.Val("now")), jsonx.ToNumber(s.Val("quietMs")), last,
			func(id string) bool { return inUse[id] }, gaveUp))
	}
	return runMigrateCase(c)
}

// TestMigrateGolden: migrationPlan, legacyCount, settledPlan and migrate
// answer as Node does (electron/herdr/migrate.golden.test.ts).
func TestMigrateGolden(t *testing.T) {
	raw, err := os.ReadFile("testdata/migrate-cases.json")
	if err != nil {
		t.Fatal(err)
	}
	doc, err := jsonx.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	cases := asList(ccGet(doc, "cases"))
	goldenRaw, err := os.ReadFile("testdata/migrate-golden.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	golden := strings.Split(strings.TrimSuffix(string(goldenRaw), "\n"), "\n")
	if len(golden) != len(cases) {
		t.Fatalf("golden has %d lines, cases %d", len(golden), len(cases))
	}
	for i, cv := range cases {
		c := objOf(cv)
		got := jsonx.MarshalString(obj("name", c.Val("name"), "out", runMigrateGoldenCase(c)))
		if got != golden[i] {
			t.Errorf("case %d %v:\n go: %s\n ts: %s", i, c.Val("name"), got, golden[i])
		}
	}
}

// TestMigrateMirrorsNode: the parts of migrate.ts this port follows.
func TestMigrateMirrorsNode(t *testing.T) {
	src := readNodeSource(t, "migrate.ts")
	for _, want := range []string{
		"const panes = (s.panes ?? []).filter(p => p?.pane_id && isCoreId(p.pane_id) === core && (!o.only || o.only.has(p.pane_id)));",
		"if (!ws?.workspace_id || isCoreId(ws.workspace_id) !== core) continue;",
		"if (!core && !o.only && out.length === 1 && out[0].panes.length === 1) {",
		".filter(w => isCoreId(w.workspace_id) === intoCore && w.label === name)",
		"return label && label !== String(t?.number ?? '') ? label : '';",
		"tab_label: label && nth > 1 ? `${label.slice(0, 56)} ${nth}` : label,",
		"title: p.turn_title || p.terminal_title_stripped || tabs.get(p.tab_id)?.label || p.pane_id,",
		"if (!p.agent && !p.sleeping && !p.tab_label && own.length <= 1) return [];",
		"o.now - (o.lastActive(p.pane_id) ?? 0) >= o.quietMs",
		"for (let i = 0; i < 30; i++) {",
		"const STAND_IN = /^hc:new-/;",
		"await deps.call('tab.rename', { tab_id: tab, label: label.slice(0, 60) });",
		"await deps.call('pane.process_info', { pane_id: pane }, 5_000)",
		"const name = ws.label || cwd?.split('/').pop() || 'workspace';",
		".sort((a, b) => size(b.workspace_id) - size(a.workspace_id))[0];",
		"skip(p, 'busy', left.join('; ').slice(0, 200));",
		"skip(p, err instanceof HerdrRpcError && err.code === 'unsupported_agent' ? 'unsupported' : 'failed', errText(err));",
		"pane = await place(launch?.cwd ?? p.cwd);",
		"const method = movedHere ? 'tab.close' : 'workspace.close';",
		"if (movedHere && !stays) await deps.call('workspace.close', { workspace_id: ws.workspace_id }).catch(() => {});",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("migrate.ts no longer has %q", want)
		}
	}
}
