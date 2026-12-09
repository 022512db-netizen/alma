package herdr

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// TestPaneReadersGolden: the readers behind the snapshot's pane extras
// (index.ts asksPerson, piAsksOnScreen, agyBoxOnScreen, piRunsByTranscript,
// agyTurnOf; turn-title.ts PaneTurnTitles) and their Go port read the same
// files and screens and answer the same, for every case in
// testdata/panereaders-cases.json (panereaders.golden.test.ts writes the
// golden).
func TestPaneReadersGolden(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX paths")
	}
	raw, err := os.ReadFile("testdata/panereaders-cases.json")
	if err != nil {
		t.Fatal(err)
	}
	doc, err := jsonx.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	cases := asList(ccGet(doc, "cases"))
	goldenRaw, err := os.ReadFile("testdata/panereaders-golden.jsonl")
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
	for i, cv := range cases {
		c := objOf(cv)
		dir := filepath.Join(root, "c"+strconv.Itoa(i))
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		line := obj("name", c.Val("name"), "out", runPaneReadersCase(t, c, dir))
		esc := strings.Trim(jsonx.MarshalString(dir), `"`)
		got := strings.ReplaceAll(jsonx.MarshalString(line), esc, "@DIR@")
		if got != golden[i] {
			t.Errorf("case %d %v:\n go: %s\n ts: %s", i, c.Val("name"), got, golden[i])
		}
	}
}

// prWithDir is v with every "@DIR@" in its strings as dir.
func prWithDir(t *testing.T, v any, dir string) any {
	esc := strings.Trim(jsonx.MarshalString(dir), `"`)
	out, err := jsonx.Parse([]byte(strings.ReplaceAll(jsonx.MarshalString(v), "@DIR@", esc)))
	if err != nil {
		t.Fatal(err)
	}
	return out
}

type prTimer struct {
	due float64
	seq int
	f   func()
}

func runPaneReadersCase(t *testing.T, c *jsonx.Object, dir string) any {
	clock := 1_000_000_000_000.0
	home := filepath.Join(dir, "home")
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatal(err)
	}
	vars := map[string]string{}
	if e, ok := c.Val("claudeEnv").(string); ok && e != "" {
		vars["CLAUDE_CONFIG_DIR"] = filepath.Join(dir, e)
	}
	calls := []any{}
	redecorates := 0
	env := jsonx.NewObject()
	if e := objOf(c.Val("env")); e != nil {
		env = e.Clone()
	}
	rec := func(r ...any) { calls = append(calls, r) }
	ask := crAnswerer(c.Val("read"))
	// setTimeout as vitest's fake timers run it.
	var timers []prTimer
	tclock, seq := 0.0, 0
	r := &PaneReaders{
		Call: func(method string, params any, timeout time.Duration) (any, error) {
			rec(method, params, float64(timeout.Milliseconds()))
			res, err := ask(jsonx.ToString(routeField(params, "pane_id")))
			var re *RPCError
			if errors.As(err, &re) {
				return nil, errors.New(re.Message)
			}
			return res, err
		},
		Redecorate: func() { redecorates++ },
		RemoteAddress: func(id string) string {
			rec("remote", id)
			s, _ := routeField(env, "remote", id).(string)
			return s
		},
		ClaudeDirs: func() []string {
			rec("claudeDirs")
			out := []string{}
			for _, d := range asAnyList(env.Val("claudeDirs")) {
				out = append(out, filepath.Join(dir, jsonx.ToString(d)))
			}
			return out
		},
		Home:   home,
		Getenv: func(k string) string { return vars[k] },
		Now:    func() float64 { return clock },
		Spawn:  func(f func()) { f() },
		After: func(ms float64, f func()) {
			seq++
			timers = append(timers, prTimer{due: tclock + ms, seq: seq, f: f})
		},
	}
	titles := &PaneTurnTitles{}

	write := func(files *jsonx.Object, ago float64) {
		for _, rel := range files.Keys() {
			file := filepath.Join(dir, rel)
			if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
				t.Fatal(err)
			}
			var b strings.Builder
			for _, l := range asAnyList(files.Val(rel)) {
				b.WriteString(jsonx.ToString(l) + "\n")
			}
			if err := os.WriteFile(file, []byte(b.String()), 0o644); err != nil {
				t.Fatal(err)
			}
			at := time.UnixMilli(int64(clock - ago))
			if err := os.Chtimes(file, at, at); err != nil {
				t.Fatal(err)
			}
		}
	}
	agoOf := func(o any) float64 {
		n, _ := ccGet(o, "ago").(float64)
		return n
	}
	if f := objOf(c.Val("files")); f != nil {
		write(f, agoOf(c))
	}
	pane := func(v any) *jsonx.Object { return objOf(prWithDir(t, v, dir)) }
	at := func(v any, i int) any {
		l := asAnyList(v)
		if i < len(l) {
			return l[i]
		}
		return nil
	}

	steps := []any{}
	for _, st := range asList(c.Val("steps")) {
		if n, ok := ccGet(st, "now").(float64); ok {
			clock = n
			continue
		}
		if set := objOf(ccGet(st, "set")); set != nil {
			for _, k := range set.Keys() {
				env.Set(k, set.Val(k))
			}
			continue
		}
		if w := objOf(ccGet(st, "write")); w != nil {
			write(w, agoOf(st))
			continue
		}
		if rm := ccGet(st, "rm"); rm != nil {
			for _, rel := range asAnyList(rm) {
				_ = os.Remove(filepath.Join(dir, jsonx.ToString(rel)))
			}
			continue
		}
		calls = []any{}
		step := jsonx.NewObject()
		so := objOf(st)
		switch {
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
				tclock = next.due
				next.f()
			}
			tclock = target
		case so.Has("asks"):
			step.Set("out", r.AsksPerson(pane(so.Val("asks"))))
		case so.Has("piAsks"):
			a := so.Val("piAsks")
			step.Set("out", r.PiAsksOnScreen(jsonx.ToString(at(a, 0)), pane(at(a, 1))))
		case so.Has("agyBox"):
			a := so.Val("agyBox")
			step.Set("out", r.AgyBoxOnScreen(jsonx.ToString(at(a, 0)), pane(at(a, 1))))
		case so.Has("piRuns"):
			a := so.Val("piRuns")
			step.Set("out", r.PiRunsByTranscript(jsonx.ToString(at(a, 0)), pane(at(a, 1))))
		case so.Has("agyTurn"):
			a := so.Val("agyTurn")
			got := r.AgyTurnOf(jsonx.ToString(at(a, 0)), pane(at(a, 1)), at(a, 2))
			step.Set("out", obj("asks", got.Asks, "busy", got.Busy, "pending", got.Pending))
		case so.Has("seen"):
			ids := []any{}
			for _, id := range titles.Seen(asAnyList(so.Val("seen"))) {
				ids = append(ids, id)
			}
			step.Set("out", ids)
		case so.Has("has"):
			step.Set("out", titles.Has(jsonx.ToString(so.Val("has"))))
		case so.Has("title"):
			a := so.Val("title")
			step.Set("out", titles.Set(jsonx.ToString(at(a, 0)), jsonx.ToString(at(a, 1)), jsonx.ToString(at(a, 2))))
		case so.Has("get"):
			a := so.Val("get")
			var out any
			if s := titles.Get(jsonx.ToString(at(a, 0)), at(a, 1)); s != "" {
				out = s
			}
			step.Set("out", out)
		default:
			t.Fatalf("unknown step %s", jsonx.MarshalString(st))
		}
		step.Set("calls", calls)
		step.Set("redecorates", float64(redecorates))
		frozen, perr := jsonx.Parse([]byte(jsonx.MarshalString(step)))
		if perr != nil {
			t.Fatal(perr)
		}
		steps = append(steps, frozen)
	}
	return obj("steps", steps)
}

// TestPaneReadersMirrorsNode: the lines of index.ts, prompt.ts and
// turn-title.ts this port follows are still there (a change to them is a
// change to port).
func TestPaneReadersMirrorsNode(t *testing.T) {
	for name, wants := range map[string][]string{
		"index.ts": {
			"if (isCoreId(p.pane_id) || p.agent !== 'claude') return false;",
			"if (!known || (!known.file && now - known.at > 30_000) || (known.file && !fs.existsSync(known.file))) {",
			"known = { file: findClaudeTranscript(s.value, cwd) ?? findClaudeTranscript(s.value, cwd, undefined, this.claudeConfigDirsNow()), at: now };",
			"const asks = claudeTurn(tailLines(known.file))?.asks === true;",
			"if (isCoreId(id) || !isPiAgent(p.agent) || p.agent_status !== 'working') {",
			"const asks = waitsOnPerson((r as { read?: { text?: string } }).read?.text ?? '');",
			"if (isCoreId(id) || p.agent !== 'agy' || p.agent_status !== 'blocked') {",
			"const box = inputBoxShows((r as { read?: { text?: string } }).read?.text ?? '');",
			"if (isCoreId(id) || this.remoteAddress(id) || !isPiAgent(p.agent) || !s?.value || !s.kind || (p.agent_status && p.agent_status !== 'idle' && p.agent_status !== 'done')) {",
			"if (!e || e.session !== s.value || (!e.file && now - e.at > 30_000)) {",
			"const runs = piTurnRuns(e.turn, e.mtime, now);",
			"if (p.agent !== 'agy' || !session || this.remoteAddress(id)) {",
			"if (!e || e.session !== session || (!e.file && now - e.at > 5_000)) {",
			"return { asks: e.turn?.asks === true, busy: transcriptBusy(e.turn, e.mtime, now), pending: e.turn?.toolPending === true && now - e.mtime < 10 * 60_000 };",
		},
		"turn-title.ts": {
			"const session = p.agent_session?.value ?? '';",
			"if (had?.session === session && had.title === title) return false;",
			"return t && session && t.session === session ? t.title : undefined;",
		},
	} {
		src := readNodeSource(t, name)
		for _, want := range wants {
			if !strings.Contains(src, want) {
				t.Errorf("%s no longer has %q", name, want)
			}
		}
	}
}
