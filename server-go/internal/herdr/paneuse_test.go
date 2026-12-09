package herdr

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// TestPaneUseGolden: index.ts used, typed, viewingTerminal, atTerminal,
// viewing and noteUse (with pruneSleep and the archive's forgetSessions)
// and their Go port keep the same record of panes in use, for every case in
// testdata/paneuse-cases.json (paneuse.golden.test.ts writes the golden).
func TestPaneUseGolden(t *testing.T) {
	raw, err := os.ReadFile("testdata/paneuse-cases.json")
	if err != nil {
		t.Fatal(err)
	}
	doc, err := jsonx.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	cases := asList(ccGet(doc, "cases"))
	goldenRaw, err := os.ReadFile("testdata/paneuse-golden.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	golden := strings.Split(strings.TrimSuffix(string(goldenRaw), "\n"), "\n")
	if len(golden) != len(cases) {
		t.Fatalf("golden has %d lines, cases %d", len(golden), len(cases))
	}
	for i, cv := range cases {
		c := objOf(cv)
		got := jsonx.MarshalString(obj("name", c.Val("name"), "out", runPaneUseCase(t, c, t.TempDir())))
		if got != golden[i] {
			t.Errorf("case %d %v:\n go: %s\n ts: %s", i, c.Val("name"), got, golden[i])
		}
	}
}

func puEntries(m map[string]float64) []any {
	out := []any{}
	for _, k := range snKeys(m) {
		out = append(out, []any{k, m[k]})
	}
	return out
}

func runPaneUseCase(t *testing.T, c *jsonx.Object, dir string) any {
	clock := 1_000_000_000_000.0
	now := func() float64 { return clock }
	asleep := NewHerdrSleep(filepath.Join(dir, "shared", "sleeping.json"), nil)
	asleep.Now = now
	sleeps := &SleepCalls{Asleep: asleep, Now: now}
	written := &LastActive{Now: now}
	archive := NewHerdrArchive(filepath.Join(dir, "data", "archived-tabs.json"))
	changed := 0.0
	u := &PaneUse{
		Now:            now,
		Archive:        archive,
		PruneSleep:     sleeps.PruneSleep,
		PruneWritten:   written.Prune,
		ArchiveChanged: func() { changed++ },
	}
	closers := map[string]func(){}
	defer func() {
		for _, close := range closers {
			close()
		}
	}()
	steps := []any{}
	for _, st := range asList(c.Val("steps")) {
		so := objOf(st)
		if v, ok := so.Val("now").(float64); ok {
			clock = v
			continue
		}
		step := jsonx.NewObject()
		switch {
		case so.Has("used"):
			u.Used(so.Val("used"))
		case so.Has("typed"):
			u.Typed(so.Val("typed"))
		case jsonx.Truthy(so.Val("view")):
			closers[jsonx.ToString(so.Val("key"))] = u.Viewing(jsonx.ToString(so.Val("view")))
		case jsonx.Truthy(so.Val("termView")):
			closers[jsonx.ToString(so.Val("key"))] = u.ViewingTerminal(jsonx.ToString(so.Val("termView")))
		case jsonx.Truthy(so.Val("close")):
			if close := closers[jsonx.ToString(so.Val("close"))]; close != nil {
				close()
			}
		case jsonx.Truthy(so.Val("closing")):
			u.SetClosing(jsonx.ToString(so.Val("closing")), jsonx.Truthy(so.Val("on")))
		case jsonx.Truthy(so.Val("archive")):
			archive.Add(objOf(so.Val("archive")))
		case jsonx.Truthy(so.Val("sleep")):
			asleep.Add(obj(
				"pane_id", so.Val("sleep"), "tab_id", "t", "workspace_id", "w", "agent", "claude",
				"agent_session", obj("agent", "claude", "value", "x"), "args", []any{}, "cwd", nil,
				"terminal_title", nil, "slept_at", 1.0, "asleep", true,
			))
		case jsonx.Truthy(so.Val("written")):
			id := jsonx.ToString(so.Val("written"))
			if written.written == nil {
				written.written = map[string]lastWrite{}
			}
			written.written[id] = lastWrite{at: 1, checked: clock, key: ""}
		case jsonx.Truthy(so.Val("at")):
			at := []any{}
			for _, id := range asAnyList(so.Val("at")) {
				s := jsonx.ToString(id)
				at = append(at, []any{s, u.AtTerminal(s, clock), u.Viewed(s)})
			}
			step.Set("at", at)
		case so.Has("snap"):
			u.NoteUse(so.Val("snap"))
		default:
			t.Fatalf("unknown step %s", jsonx.MarshalString(st))
		}
		writtenIDs := []any{}
		for _, k := range snKeys(written.written) {
			writtenIDs = append(writtenIDs, k)
		}
		sleepIDs := []string{}
		for _, p := range asleep.List() {
			sleepIDs = append(sleepIDs, jsonx.ToString(p.Val("pane_id")))
		}
		sort.Strings(sleepIDs)
		sleepList := []any{}
		for _, id := range sleepIDs {
			sleepList = append(sleepList, id)
		}
		archived := []any{}
		for _, a := range archive.List() {
			archived = append(archived, a.Val("id"))
		}
		step.Set("lastUsed", puEntries(u.lastUsed))
		step.Set("typedAt", puEntries(u.typedAt))
		step.Set("written", writtenIDs)
		step.Set("sleepMissing", puEntries(sleeps.sleepMissing))
		step.Set("asleep", sleepList)
		step.Set("archived", archived)
		step.Set("changed", changed)
		frozen, err := jsonx.Parse([]byte(jsonx.MarshalString(step)))
		if err != nil {
			t.Fatal(err)
		}
		steps = append(steps, frozen)
	}
	return obj("steps", steps)
}

// TestPaneUseMirrorsNode: the lines of index.ts this port follows are
// still there (a change to them is a change to port).
func TestPaneUseMirrorsNode(t *testing.T) {
	src := readNodeSource(t, "index.ts")
	for _, want := range []string{
		"export const TYPED_QUIT_MS = 60_000;",
		"if (typeof paneId === 'string' && paneId) this.lastUsed.set(paneId, Date.now());",
		"if (typeof paneId === 'string' && paneId) this.typedAt.set(paneId, Date.now());",
		"const n = (this.terminalViews.get(paneId) ?? 1) - 1;",
		"if (this.terminalViews.has(paneId)) return true;",
		"return at !== undefined && now - at <= TYPED_QUIT_MS;",
		"const n = (this.viewers.get(paneId) ?? 1) - 1;",
		"if (p.agent_status === 'working' || p.agent_status === 'blocked' || p.focused || this.viewers.has(p.pane_id)) this.lastUsed.set(p.pane_id, now);",
		"const ran = p.agent ? `${p.agent}\\n${p.agent_session?.value ?? ''}` : '';",
		"if (ran && this.agentSeenReady && this.agentSeen.get(p.pane_id) !== ran) this.lastUsed.set(p.pane_id, now);",
		"if (ran) this.agentSeen.set(p.pane_id, ran);",
		"else this.agentSeen.delete(p.pane_id);",
		"for (const id of this.agentSeen.keys()) if (!ids.has(id)) this.agentSeen.delete(id);",
		"this.agentSeenReady = true;",
		"if (agent && p.agent_session?.value && !this.closing.has(p.pane_id)) open.push({ agent, session: p.agent_session.value });",
		"for (const [id, at] of this.typedAt) if (!ids.has(id) || now - at > TYPED_QUIT_MS) this.typedAt.delete(id);",
		"if (panes.length) this.pruneSleep(ids);",
		"for (const id of this.writtenAt.keys()) if (!ids.has(id)) this.writtenAt.delete(id);",
		"if (this.archive.forgetSessions(open)) this.archiveChanged();",
		"else if (now - since > 5 * 60_000) {",
		"this.noteUse(message.snapshot);",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("index.ts no longer has %q", want)
		}
	}
}
