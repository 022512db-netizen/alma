package herdr

import (
	"errors"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

func runTurnTitlesCase(t *testing.T, c *jsonx.Object, dir string) any {
	file := filepath.Join(dir, "sub", "turn-titles.json")
	if c.Val("file") == false {
		file = ""
	}
	if s, ok := c.Val("initial").(string); ok && file != "" {
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(s), 0o644); err != nil {
			t.Fatal(err)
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
	var calls []func(string, error)
	started := []any{}
	settled := [][2]any{}
	summarize := func(text string, done func(string, error)) {
		started = append(started, []any{float64(len(calls)), text})
		calls = append(calls, done)
	}
	newTT := func() *TurnTitles {
		return NewTurnTitles(TurnTitlesOptions{
			Summarize:   summarize,
			TimeoutMS:   jsonx.ToNumber(c.Val("timeoutMs")) * float64(btoi(c.Has("timeoutMs"))),
			File:        file,
			Concurrency: int(jsonx.ToNumber(c.Val("concurrency"))) * btoi(c.Has("concurrency")),
			After:       after,
			Warn:        func(string, ...any) {},
		})
	}
	tt := newTT()
	out := []any{}
	for _, ov := range asList(c.Val("ops")) {
		op := objOf(ov)
		started, settled = []any{}, [][2]any{}
		var r any
		switch op.Val("op") {
		case "title":
			timeout := 0.0
			if op.Val("timeout") == "inf" {
				timeout = math.Inf(1)
			} else if op.Has("timeout") {
				timeout = jsonx.ToNumber(op.Val("timeout"))
				if timeout == 0 {
					// Node's 0 is a 0 ms wait; TitleOfAsync's 0 is the default.
					timeout = math.SmallestNonzeroFloat64
				}
			}
			tag := op.Val("tag")
			tt.TitleOfAsync(jsonx.ToString(op.Val("session")), jsonx.ToString(op.Val("id")), jsonx.ToString(op.Val("text")), timeout, func(s string) {
				settled = append(settled, [2]any{tag, ttNull(s)})
			})
		case "answer":
			n := int(jsonx.ToNumber(op.Val("n")))
			if n < len(calls) {
				if e, ok := op.Val("error").(string); ok {
					calls[n]("", errors.New(e))
				} else {
					raw, _ := op.Val("raw").(string)
					calls[n](raw, nil)
				}
			}
		case "advance":
			target := tclock + jsonx.ToNumber(op.Val("ms"))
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
		case "save":
			tt.Save()
		case "reload":
			tt = newTT()
		case "file":
			if file != "" {
				if b, err := os.ReadFile(file); err == nil {
					r = string(b)
				}
			}
		default:
			t.Fatalf("unknown op %s", jsonx.MarshalString(op))
		}
		sort.SliceStable(settled, func(i, j int) bool { return settled[i][0].(string) < settled[j][0].(string) })
		sl := []any{}
		for _, s := range settled {
			sl = append(sl, []any{s[0], s[1]})
		}
		out = append(out, []any{op.Val("op"), started, sl, r})
	}
	return out
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}

// TestTurnTitlesGolden: turn-title.ts TurnTitles and its Go port queue,
// time out, cache and save the same titles, for every case in
// testdata/turntitles-cases.json (turntitles.golden.test.ts writes the
// golden).
func TestTurnTitlesGolden(t *testing.T) {
	raw, err := os.ReadFile("testdata/turntitles-cases.json")
	if err != nil {
		t.Fatal(err)
	}
	doc, err := jsonx.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	cases := asList(ccGet(doc, "cases"))
	goldenRaw, err := os.ReadFile("testdata/turntitles-golden.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	golden := strings.Split(strings.TrimSuffix(string(goldenRaw), "\n"), "\n")
	if len(golden) != len(cases) {
		t.Fatalf("golden has %d lines, cases %d", len(golden), len(cases))
	}
	root := t.TempDir()
	for i, cv := range cases {
		c := objOf(cv)
		dir := filepath.Join(root, "c"+jsonx.FormatNumber(float64(i)))
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		got := jsonx.MarshalString(obj("name", c.Val("name"), "out", runTurnTitlesCase(t, c, dir)))
		if got != golden[i] {
			t.Errorf("case %d %v:\n go: %.3000s\n ts: %.3000s", i, c.Val("name"), got, golden[i])
		}
	}
}

// TestTurnTitlesMirrorsNode: the lines of TurnTitles this port follows are
// still there.
func TestTurnTitlesMirrorsNode(t *testing.T) {
	src := readNodeSource(t, "turn-title.ts")
	for _, want := range []string{
		"const CACHE_SIZE = 500;",
		"export const TURN_TITLE_CONCURRENCY = 2;",
		"const SAVE_DELAY_MS = 1_000;",
		"const urgent = Number.isFinite(timeoutMs);",
		"const key = `${session}\\u0000${turn.id}`;",
		"} else if (urgent && entry.job && !entry.job.urgent) {",
		"const at = this.queue.findIndex(j => !j.urgent);",
		"while (this.running < this.concurrency && this.queue.length) {",
		"if (entry) entry.job = null;",
		".then(raw => grounded(cleanTitle(raw), text))",
		"while (this.cache.size > CACHE_SIZE) this.cache.delete(this.cache.keys().next().value!);",
		"for (const e of saved.slice(-CACHE_SIZE)) {",
		"if (Array.isArray(e) && typeof e[0] === 'string' && typeof e[1] === 'string' && e[1] && !isGenericTurnTitle(e[1])) this.cache.set(e[0], e[1]);",
		"fs.writeFileSync(tmp, JSON.stringify([...this.cache]));",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("turn-title.ts no longer has %q", want)
		}
	}
}
