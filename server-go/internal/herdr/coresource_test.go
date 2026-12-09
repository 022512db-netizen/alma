package herdr

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// TestCoreSourceGolden runs testdata/coresource-cases.json the way
// electron/herdr/coresource.golden.test.ts runs it through HerdrCoreSource,
// and compares the output to its golden, byte for byte.
func TestCoreSourceGolden(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	t.Setenv("CODEX_HOME", "")
	raw, err := os.ReadFile("testdata/coresource-cases.json")
	if err != nil {
		t.Fatal(err)
	}
	doc, err := jsonx.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	cases := asList(ccGet(doc, "cases"))
	goldenRaw, err := os.ReadFile("testdata/coresource-golden.jsonl")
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
		line.Set("out", csrcRun(t, dir, ccFill(raw, dir)))
		esc := strings.Trim(jsonx.MarshalString(dir), `"`)
		got := strings.ReplaceAll(jsonx.MarshalString(line), esc, "@DIR@")
		if got != golden[i] {
			t.Errorf("case %d:\n go: %s\n ts: %s", i, got, golden[i])
		}
	}
}

// csrcClient is the test's hc: it answers from the step and keeps the
// calls made.
type csrcClient struct {
	mu      sync.Mutex
	step    func() any
	screens map[string]string
	calls   []any
}

func (c *csrcClient) log(v ...any) {
	c.mu.Lock()
	c.calls = append(c.calls, v)
	c.mu.Unlock()
}

func (c *csrcClient) Call(method string, params any, _ time.Duration) (any, error) {
	p := paramMap(params)
	step := c.step()
	switch method {
	case "terminal.list":
		if e := ccGet(step, "listError"); e != nil {
			return nil, errors.New(ccStr(e))
		}
		o := jsonx.NewObject()
		o.Set("terminals", ccGet(step, "terminals"))
		return o, nil
	case "doc.get":
		c.log("doc.get", p["name"])
		l := ccGet(step, "layout")
		if l == "throw" {
			return nil, errors.New("no doc")
		}
		return l, nil
	case "terminal.read":
		c.log("read", p["terminal"])
		c.mu.Lock()
		text := c.screens[p["terminal"].(string)]
		c.mu.Unlock()
		o := jsonx.NewObject()
		o.Set("text", text)
		return o, nil
	case "terminal.label":
		c.log("label", p["terminal"], p["labels"])
		return jsonx.NewObject(), nil
	case "hello":
		c.log("hello")
		h := ccGet(step, "hello")
		if h == "throw" {
			return nil, errors.New("old hc")
		}
		if h == nil {
			h = []any{}
		}
		o := jsonx.NewObject()
		o.Set("features", h)
		return o, nil
	}
	c.log("unexpected", method)
	return nil, errors.New("unexpected " + method)
}

// paramMap is a call's params, given as a map or an object.
func paramMap(params any) map[string]any {
	if m, ok := params.(map[string]any); ok {
		return m
	}
	m := map[string]any{}
	if o := objOf(params); o != nil {
		for _, k := range o.Keys() {
			m[k] = o.Val(k)
		}
	}
	return m
}

func csrcRun(t *testing.T, dir string, c any) any {
	ccWrite(t, dir, ccGet(c, "files"), ccGet(c, "mtimes"))
	var mu sync.Mutex
	step := asList(ccGet(c, "steps"))[0]
	getStep := func() any {
		mu.Lock()
		defer mu.Unlock()
		return step
	}
	client := &csrcClient{step: getStep, screens: map[string]string{}}
	var ps any
	procAsks := 0
	// What Node does once a promise settles: run in order, after the look.
	var queue []func()
	var qmu sync.Mutex
	dead := func(pid float64) bool {
		for _, d := range asList(ccGet(getStep(), "dead")) {
			if ccNum(d) == pid {
				return true
			}
		}
		return false
	}
	src := NewCoreSource(client, CoreSourceOptions{
		Home:             dir,
		AppSocket:        filepath.Join(dir, "app", "herdr-app.sock"),
		Windows:          ccGet(c, "windows") == true,
		ClaudeConfigDirs: func() []string { return []string{} },
		Processes: func() (*Processes, error) {
			qmu.Lock()
			procAsks++
			p := ps
			qmu.Unlock()
			return ccProcesses(p), nil
		},
		Codex: csCodex{answer: func() any { return ccGet(getStep(), "codex") }, calls: &[]any{}},
		MachineExec: func(machine, _ string, timeoutS int) (MachineResult, error) {
			client.log("exec", machine, float64(timeoutS))
			return MachineResult{Code: 1}, nil
		},
		MirrorDir: filepath.Join(dir, "mirror"),
		AskStart:  func(bool, float64) (string, bool) { return "", true },
		Go: func(f func()) {
			qmu.Lock()
			queue = append(queue, f)
			qmu.Unlock()
		},
		Alive: func(pid float64) bool { return !dead(pid) },
		Now:   func() float64 { return ccNum(ccGet(getStep(), "now")) },
	})
	settle := func() {
		for {
			qmu.Lock()
			if len(queue) == 0 {
				qmu.Unlock()
				return
			}
			f := queue[0]
			queue = queue[1:]
			qmu.Unlock()
			f()
		}
	}
	out := []any{}
	for _, st := range asList(ccGet(c, "steps")) {
		mu.Lock()
		step = st
		mu.Unlock()
		qmu.Lock()
		if v := ccGet(st, "ps"); v != nil {
			ps = v
		}
		procAsks = 0
		qmu.Unlock()
		sc := ccGet(st, "screens")
		client.mu.Lock()
		for _, a := range ccKeys(sc) {
			client.screens[a] = ccStr(ccGet(sc, a))
		}
		client.calls = []any{}
		client.mu.Unlock()
		for _, rel := range asList(ccGet(st, "remove")) {
			os.Remove(filepath.Join(dir, ccStr(rel)))
		}
		ccWrite(t, dir, ccGet(st, "files"), ccGet(st, "mtimes"))
		var snap any
		if s, err := src.Snapshot(); err != nil {
			e := jsonx.NewObject()
			e.Set("error", err.Error())
			snap = e
		} else {
			snap = s
		}
		settle()
		o := jsonx.NewObject()
		o.Set("snap", snap)
		client.mu.Lock()
		o.Set("calls", append([]any{}, client.calls...))
		client.mu.Unlock()
		qmu.Lock()
		o.Set("procAsks", float64(procAsks))
		qmu.Unlock()
		if v := ccGet(st, "unreadable"); v != nil {
			u := jsonx.NewObject()
			for _, a := range asList(v) {
				if bad, ok := src.MachineUnreadable(ccStr(a)); ok {
					u.Set(ccStr(a), bad)
				} else {
					u.Set(ccStr(a), nil)
				}
			}
			o.Set("unreadable", u)
		}
		if v := ccGet(st, "transcripts"); v != nil {
			got := []any{}
			for _, x := range asList(v) {
				l := asList(x)
				file, home, err := src.RemoteTranscript(ccStr(l[0]), ccStr(l[1]), ccStr(l[2]))
				r := jsonx.NewObject()
				if err != nil {
					r.Set("error", err.Error())
				} else {
					r.Set("file", file)
					if home == "" {
						r.Set("home", nil)
					} else {
						r.Set("home", home)
					}
				}
				got = append(got, r)
			}
			o.Set("transcripts", got)
		}
		if v := ccGet(st, "explain"); v != nil {
			e := jsonx.NewObject()
			for _, a := range asList(v) {
				if m := src.ExplainCodex(ccStr(a)); m != nil {
					e.Set(ccStr(a), m.JSON())
				} else {
					e.Set(ccStr(a), nil)
				}
			}
			o.Set("explain", e)
		}
		if v := ccGet(st, "features"); v != nil {
			f := jsonx.NewObject()
			for _, n := range asList(v) {
				f.Set(ccStr(n), src.HasFeature(ccStr(n), time.Second))
			}
			o.Set("features", f)
			n := 0
			client.mu.Lock()
			for _, x := range client.calls {
				if x.([]any)[0] == "hello" {
					n++
				}
			}
			client.mu.Unlock()
			o.Set("featureCalls", float64(n))
		}
		if ccGet(st, "under") == true {
			under := []any{}
			for _, p := range src.codexUnderShells() {
				u := jsonx.NewObject()
				u.Set("paneId", p.PaneID)
				u.Set("started", p.Started)
				if p.Resume != "" {
					u.Set("resume", p.Resume)
				} else if p.Resumed {
					u.Set("resumed", true)
				}
				under = append(under, u)
			}
			o.Set("under", under)
		}
		out = append(out, o)
	}
	return out
}

// TestCoreSourceMirrorsNode: the parts of core-source.ts this port follows.
func TestCoreSourceMirrorsNode(t *testing.T) {
	src := readNodeSource(t, "core-source.ts")
	for _, want := range []string{
		"const LAYOUT_DOC = 'herdr-app';",
		"this.client.call('terminal.list', {}, 5_000)",
		"this.lastTerminals = new Map(terminals.map(t => [t.address, t.foreground?.pid ?? t.pid ?? 0]));",
		"new Set(terminals.filter(t => seen.terminals.has(t.address) && (t.status_ms ?? 0) <= seen.at).map(t => t.address)),",
		"return { code: r?.code ?? null, stdout: Buffer.from(r?.stdout ?? '', 'base64') };",
		"await Promise.race([Promise.all(looks), sleep(1_500)]);",
		"for (const name of this.machines.keys()) if (!wanted.has(name) && !terminals.some(t => machineOf(t.address) === name)) this.machines.delete(name);",
		"return miss?.rivals ? { ...miss, rivals: miss.rivals.map(coreId) } : miss;",
		"if (!this.features || Date.now() - this.features.at > 60_000) {",
		"if (words.includes('app-server')) continue;",
		"{ timeout: 10_000, maxBuffer: 32 * 1024 * 1024, windowsHide: true },",
		"execFile('ps', ['-A', '-ww', '-o', 'pid=,ppid=,etime=,command='], { timeout: 3_000, maxBuffer: 32 * 1024 * 1024 }",
		windowsPS,
	} {
		if !strings.Contains(src, want) {
			t.Errorf("core-source.ts changed: %q gone", want)
		}
	}
}
