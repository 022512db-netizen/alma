package herdr

import (
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// TestCoreClaudeGolden runs testdata/coreclaude-cases.json step by step and
// compares each line to testdata/coreclaude-golden.jsonl, which
// electron/herdr/coreclaude.golden.test.ts writes from HerdrCoreSource
// (HERDR_GOLDEN_UPDATE=1).
func TestCoreClaudeGolden(t *testing.T) {
	raw, err := os.ReadFile("testdata/coreclaude-cases.json")
	if err != nil {
		t.Fatal(err)
	}
	doc, err := jsonx.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	cases := asList(ccGet(doc, "cases"))
	goldenRaw, err := os.ReadFile("testdata/coreclaude-golden.jsonl")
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
		line.Set("out", ccRun(t, dir, ccFill(raw, dir)))
		esc := strings.Trim(jsonx.MarshalString(dir), `"`)
		got := strings.ReplaceAll(jsonx.MarshalString(line), esc, "@DIR@")
		if got != golden[i] {
			t.Errorf("case %d:\n go: %s\n ts: %s", i, got, golden[i])
		}
	}
}

func ccGet(v any, k string) any {
	o, _ := v.(*jsonx.Object)
	if o == nil {
		return nil
	}
	return o.Val(k)
}

func ccStr(v any) string { s, _ := v.(string); return s }

func ccNum(v any) float64 { f, _ := v.(float64); return f }

func ccKeys(v any) []string {
	o, _ := v.(*jsonx.Object)
	if o == nil {
		return nil
	}
	return o.Keys()
}

func ccFill(v any, dir string) any {
	switch v := v.(type) {
	case string:
		return strings.ReplaceAll(v, "@DIR@", dir)
	case []any:
		out := make([]any, len(v))
		for i, x := range v {
			out[i] = ccFill(x, dir)
		}
		return out
	case *jsonx.Object:
		if v == nil {
			return v
		}
		out := jsonx.NewObject()
		for _, k := range v.Keys() {
			out.Set(k, ccFill(v.Val(k), dir))
		}
		return out
	}
	return v
}

// ccDefaultMtime is a file's mtime when the case gives none: the same on every run.
const ccDefaultMtime = 1_000_000_100

func ccWrite(t *testing.T, dir string, files, mtimes any) {
	set := func(rel string, s float64) {
		at := time.Unix(int64(s), 0)
		if err := os.Chtimes(filepath.Join(dir, rel), at, at); err != nil {
			t.Fatal(err)
		}
	}
	for _, rel := range ccKeys(files) {
		p := filepath.Join(dir, rel)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(ccStr(ccGet(files, rel))), 0o644); err != nil {
			t.Fatal(err)
		}
		if o, _ := mtimes.(*jsonx.Object); o == nil || !o.Has(rel) {
			set(rel, ccDefaultMtime)
		}
	}
	for _, rel := range ccKeys(mtimes) {
		set(rel, ccNum(ccGet(mtimes, rel)))
	}
}

func ccSorted[V any](m map[string]V, f func(V) any) *jsonx.Object {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	o := jsonx.NewObject()
	for _, k := range keys {
		o.Set(k, f(m[k]))
	}
	return o
}

func ccProcesses(v any) *Processes {
	p := &Processes{By: map[int]ProcessInfo{}}
	for _, e := range asList(v) {
		l := asList(e)
		info := ProcessInfo{PPID: int(ccNum(l[1])), Start: ccNum(l[2]), Command: ccStr(l[3])}
		if len(l) > 4 {
			info.Argv = []string{}
			for _, a := range asList(l[4]) {
				info.Argv = append(info.Argv, ccStr(a))
			}
		}
		p.set(int(ccNum(l[0])), info)
	}
	return p
}

func ccRun(t *testing.T, dir string, c any) any {
	for _, d := range asList(ccGet(c, "mkdirs")) {
		os.MkdirAll(filepath.Join(dir, ccStr(d)), 0o755)
	}
	ccWrite(t, dir, ccGet(c, "files"), ccGet(c, "mtimes"))
	links := ccGet(c, "links")
	for _, rel := range ccKeys(links) {
		if err := os.Symlink(ccStr(ccGet(links, rel)), filepath.Join(dir, rel)); err != nil {
			t.Fatal(err)
		}
	}
	extra := []string{}
	for _, d := range asList(ccGet(c, "extraDirs")) {
		if ccStr(d) == "" {
			extra = append(extra, "")
		} else {
			extra = append(extra, filepath.Join(dir, ccStr(d)))
		}
	}
	var step any
	ps := &Processes{By: map[int]ProcessInfo{}}
	screens := map[string]string{}
	asked := 0
	var reads []string
	var labels []any
	cc := NewCoreClaude(CoreClaudeDeps{
		Home:         dir,
		Windows:      ccGet(c, "windows") == true,
		ConfigDirs:   func() []string { return extra },
		AskProcesses: func() { asked++ },
		ReadScreen:   func(address string) { reads = append(reads, address) },
		Label: func(address string, l *jsonx.Object) {
			labels = append(labels, []any{address, l})
		},
		Alive: func(pid int) bool {
			for _, d := range asList(ccGet(step, "dead")) {
				if int(ccNum(d)) == pid {
					return false
				}
			}
			return true
		},
		Now: func() float64 { return ccNum(ccGet(step, "now")) },
	})
	out := []any{}
	for _, s := range asList(ccGet(c, "steps")) {
		step = s
		if v := ccGet(s, "ps"); v != nil {
			ps = ccProcesses(v)
		}
		sc := ccGet(s, "screens")
		for _, a := range ccKeys(sc) {
			screens[a] = ccStr(ccGet(sc, a))
		}
		asked, reads, labels = 0, []string{}, []any{}
		for _, rel := range asList(ccGet(s, "remove")) {
			os.Remove(filepath.Join(dir, ccStr(rel)))
		}
		ccWrite(t, dir, ccGet(s, "files"), ccGet(s, "mtimes"))
		var terminals []*jsonx.Object
		for _, x := range asList(ccGet(s, "terminals")) {
			terminals = append(terminals, x.(*jsonx.Object))
		}
		cc.FindClaudeSessions(terminals)
		cc.FollowWritten(terminals)
		each := []any{}
		addresses := map[string]bool{}
		for _, term := range terminals {
			addresses[addressOf(term)] = true
			agent := cc.AgentOf(term)
			var file any
			if f := cc.ClaudeSession(pidOrFg(term)); f != nil {
				file = f.JSON()
			}
			var session any
			switch {
			case agent == "pi" || agent == "agy":
				session = "skip"
			case agent == "claude":
				if MachineOf(addressOf(term)) == "" {
					if o := cc.ClaudeSessionOf(term); o != nil {
						session = o
					}
				}
			default:
				if o := LabelledSession(term, agent); o != nil {
					session = o
				}
			}
			o := jsonx.NewObject()
			o.Set("address", addressOf(term))
			if agent == "" {
				o.Set("agent", nil)
			} else {
				o.Set("agent", agent)
			}
			o.Set("session", session)
			o.Set("file", file)
			o.Set("labels", term.Val("labels"))
			each = append(each, o)
		}
		cc.ForgetTitles(addresses)
		// Node's answers come after the look, as the promises settle.
		if asked > 0 {
			cc.SetProcesses(ps)
		}
		for _, a := range reads {
			if screens[a] != "throw" {
				cc.ScreenRead(a, screens[a])
			}
		}
		o := jsonx.NewObject()
		o.Set("asked", asked)
		o.Set("reads", reads)
		o.Set("labels", labels)
		o.Set("terminals", each)
		o.Set("found", ccSorted(cc.found, func(v string) any { return v }))
		o.Set("written", ccSorted(cc.written, func(v claudeWent) any { return []any{v.from, v.id} }))
		o.Set("lastFound", ccSorted(cc.lastFound, func(v claudeLast) any { return []any{v.fg, v.id} }))
		o.Set("titles", ccSorted(cc.titles, func(v claudeTitle) any {
			if v.title == "" {
				return []any{v.at, nil}
			}
			return []any{v.at, v.title}
		}))
		out = append(out, o)
	}
	checks := []any{}
	for _, ch := range asList(ccGet(c, "labelChecks")) {
		l := asList(ch)
		term := jsonx.NewObject()
		term.Set("address", "x")
		if l[0] != nil {
			term.Set("labels", l[0])
		}
		if o := LabelledSession(term, ccStr(l[1])); o != nil {
			checks = append(checks, o)
		} else {
			checks = append(checks, nil)
		}
	}
	res := jsonx.NewObject()
	res.Set("steps", out)
	res.Set("checks", checks)
	return res
}
