package herdr

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// TestCallRouteGolden: HerdrService's call routing (index.ts) and its Go
// port give the same answers, make the same calls and keep the same state
// for every case in testdata/callroute-cases.json (callroute.golden.test.ts
// writes the golden).
func TestCallRouteGolden(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("sh + git, POSIX paths")
	}
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	raw, err := os.ReadFile("testdata/callroute-cases.json")
	if err != nil {
		t.Fatal(err)
	}
	doc, err := jsonx.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	cases := asList(ccGet(doc, "cases"))
	goldenRaw, err := os.ReadFile("testdata/callroute-golden.jsonl")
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
	t.Setenv("SHELL", "/usr/bin/false")
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	for i, c := range cases {
		dir := filepath.Join(root, "c"+strconv.Itoa(i))
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		esc := strings.Trim(jsonx.MarshalString(dir), `"`)
		cv, err := jsonx.Parse([]byte(strings.ReplaceAll(jsonx.MarshalString(c), "@DIR@", esc)))
		if err != nil {
			t.Fatal(err)
		}
		out, names := crRun(t, cv.(*jsonx.Object), dir)
		line := jsonx.NewObject()
		line.Set("name", ccGet(c, "name"))
		line.Set("out", out)
		got := strings.ReplaceAll(jsonx.MarshalString(line), esc, "@DIR@")
		// A worktree has a name picked at random (its folder's and its branch's).
		for _, m := range crPickedRe.FindAllStringSubmatch(got, -1) {
			names = append(names, m[1])
		}
		for _, n := range names {
			got = strings.ReplaceAll(got, n, "@BRANCH@")
		}
		if got != golden[i] {
			t.Errorf("case %d:\n go: %s\n ts: %s", i, got, golden[i])
		}
	}
}

var crPickedRe = regexp.MustCompile(`/worktrees/app/([a-z0-9]+(?:-[a-z0-9]+)+)`)

// crAnswerer is the driver's answerer: {$throw: {code?, message}} fails,
// {$seq: [...]} answers in turn (the last again), else the value; a method
// the case doesn't name answers {ok: true}.
func crAnswerer(table any) func(method string) (any, error) {
	turns := map[string]int{}
	return func(method string) (any, error) {
		t := objOf(table)
		if t == nil || !t.Has(method) {
			return obj("ok", true), nil
		}
		a := t.Val(method)
		if seq, ok := ccGet(a, "$seq").([]any); ok {
			n := turns[method]
			turns[method] = n + 1
			a = seq[min(n, len(seq)-1)]
		}
		if th := objOf(ccGet(a, "$throw")); th != nil {
			msg := ccStr(th.Val("message"))
			if code, ok := th.Val("code").(string); ok && code != "" {
				return nil, &RPCError{Code: code, Message: msg}
			}
			return nil, errors.New(msg)
		}
		return a, nil
	}
}

type crCore struct {
	c      *jsonx.Object
	answer func(string) (any, error)
	record func(...any)
}

func (f *crCore) Call(method string, params *jsonx.Object, timeout time.Duration) (any, error) {
	f.record("core", method, params, float64(timeout.Milliseconds()))
	return f.answer(method)
}

func (f *crCore) HasAgent(name string) bool {
	for _, a := range asList(f.c.Val("agents")) {
		if a == name {
			return true
		}
	}
	return false
}

func (f *crCore) MachineExec() MachineExec {
	return func(machine, line string, timeoutS int) (MachineResult, error) {
		repoAsk := strings.HasPrefix(line, "git -C ")
		kind := "worktree"
		a := f.c.Val("worktree")
		if repoAsk {
			kind = "repo"
			a = ccGet(f.c.Val("repo"), machine)
		}
		f.record("exec", kind, machine, float64(timeoutS))
		if a == nil || a == "throw" {
			return MachineResult{}, errors.New("unreachable")
		}
		code := 0
		if n, ok := ccGet(a, "code").(float64); ok {
			code = int(n)
		}
		return MachineResult{Code: code, Stdout: []byte(ccStr(ccGet(a, "stdout")))}, nil
	}
}

func crGit(t *testing.T, repo string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = repo
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func crRun(t *testing.T, c *jsonx.Object, dir string) (any, []string) {
	home := filepath.Join(dir, "home")
	t.Setenv("HOME", home)
	t.Setenv("ALMA_WORKTREES_DIR", filepath.Join(dir, "worktrees"))
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatal(err)
	}
	if jsonx.Truthy(c.Val("repo")) {
		repo := filepath.Join(dir, "app")
		if err := os.MkdirAll(filepath.Join(repo, "web"), 0o755); err != nil {
			t.Fatal(err)
		}
		crGit(t, repo, "init", "-q", "-b", "main")
		if err := os.WriteFile(filepath.Join(repo, "web", "x"), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		crGit(t, repo, "add", ".")
		crGit(t, repo, "commit", "-qm", "x")
	}
	dataDir := filepath.Join(dir, "data")
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if files := objOf(c.Val("files")); files != nil {
		for _, name := range files.Keys() {
			if err := os.WriteFile(filepath.Join(dataDir, name), []byte(ccStr(files.Val(name))), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	var calls []any
	var sleeps []any
	redecorated := 0
	var logs []any
	record := func(x ...any) { calls = append(calls, append([]any{}, x...)) }
	old := crAnswerer(c.Val("old"))
	var core RouteCore
	if cc := objOf(c.Val("core")); cc != nil {
		core = &crCore{c: cc, answer: crAnswerer(cc.Val("answers")), record: record}
	}
	herdrOn, coreOn := true, false
	if b := objOf(c.Val("backends")); b != nil {
		herdrOn, coreOn = b.Val("herdr") == true, b.Val("core") == true
	}
	var snap *jsonx.Object
	if s, has := c.Get("snapshot"); has {
		snap = objOf(s)
	} else {
		panes, _ := c.Val("panes").([]any)
		if panes == nil {
			panes = []any{}
		}
		snap = obj("workspaces", []any{}, "panes", panes)
	}
	r := NewCallRouter(dataDir,
		func(method string, params any, timeout time.Duration) (any, error) {
			record("old", method, params, float64(timeout.Milliseconds()))
			return old(method)
		},
		core,
		func() (bool, bool) { return herdrOn, coreOn },
		func() *jsonx.Object { return snap },
		func() { redecorated++ },
	)
	fixed := func() float64 { return 1_000_000_000_000 }
	r.Worktrees = NewWorktreeSettings(filepath.Join(dataDir, "worktree-settings.json"), fixed)
	var asks []func()
	r.Repos = NewGitRepoCache(func() { r.redecorate() }, func() MachineExec { return r.machineExec() }, 0, fixed)
	r.Repos.goFn = func(f func()) { asks = append(asks, f) }
	r.Sleep = func(ms int) { sleeps = append(sleeps, float64(ms)) }
	r.Home = func() string { return home }
	r.Logf = func(format string, args ...any) { logs = append(logs, fmt.Sprintf(format, args...)) }

	fast := jsonx.Truthy(c.Val("fastSleep"))
	var names []string
	steps := []any{}
	for _, st := range asList(c.Val("steps")) {
		calls, sleeps = []any{}, []any{}
		step := jsonx.NewObject()
		if call := asList(ccGet(st, "call")); call != nil {
			timeout := 10 * time.Second
			if len(call) > 2 {
				timeout = time.Duration(call[2].(float64)) * time.Millisecond
			}
			res, err := r.CallDirect(ccStr(call[0]), call[1], timeout)
			if err != nil {
				step = crFailure(err)
			} else {
				if wt := objOf(ccGet(res, "worktree")); wt != nil {
					b, ok1 := wt.Val("branch").(string)
					p, ok2 := wt.Val("path").(string)
					if ok1 && ok2 {
						names = append(names, b, filepath.Base(p))
					}
				}
				step.Set("r", res)
			}
			if fast {
				step.Set("sleeps", sleeps)
			}
		} else if ex := asList(ccGet(st, "extras")); ex != nil {
			var panes []any
			if len(ex) > 1 {
				panes = asList(ex[1])
				if panes == nil {
					panes = []any{}
				}
			} else {
				panes, _ = ccGet(snap, "panes").([]any)
			}
			var extras any
			if e := r.WorkspaceExtras(ccStr(ex[0]), panes); e != nil {
				extras = e
			}
			step.Set("extras", extras)
			for len(asks) > 0 {
				f := asks[0]
				asks = asks[1:]
				f()
			}
		} else {
			t.Fatalf("unknown step %s", jsonx.MarshalString(st))
		}
		step.Set("calls", calls)
		step.Set("redecorated", float64(redecorated))
		step.Set("dirs", r.Dirs.All())
		steps = append(steps, step)
	}
	file := func(n string) any {
		b, err := os.ReadFile(filepath.Join(dataDir, n))
		if err != nil {
			return nil
		}
		return string(b)
	}
	kept := jsonx.NewObject()
	for _, id := range asList(c.Val("kept")) {
		if s, ok := r.Worktrees.Get(ccStr(id), ""); ok {
			kept.Set(ccStr(id), s.Object())
		} else {
			kept.Set(ccStr(id), nil)
		}
	}
	if logs == nil {
		logs = []any{}
	}
	out := obj("steps", steps, "kept", kept, "logs", logs, "dirsFile", file("workspace-dirs.json"), "settingsFile", file("worktree-settings.json"))
	return out, names
}

func crFailure(err error) *jsonx.Object {
	var re *RPCError
	if errors.As(err, &re) {
		return obj("error", obj("code", re.Code, "message", re.Message))
	}
	return obj("error", obj("message", err.Error()))
}

// TestCallRouteMirrorsNode: the lines of index.ts this port follows are
// still there (a change to them is a change to port).
func TestCallRouteMirrorsNode(t *testing.T) {
	src := readNodeSource(t, "index.ts")
	for _, want := range []string{
		"if ((method === 'tab.create' || method === 'workspace.create') && 'worktree' in p) {",
		"if (worktree === true || (worktree && typeof worktree === 'object')) return this.withWorktree(method, again, worktree, timeoutMs);",
		"dirs = normalizeWorkspaceDirs(extra_dirs, typeof rest.cwd === 'string' ? rest.cwd : null);",
		"if (method === 'agent.start' && this.workspaceDirs.any() && typeof p.pane_id === 'string' && typeof p.kind === 'string') {",
		"const q = withDirs === args ? params : { ...(params as object), args: withDirs };",
		"if (method === 'workspace.close' && typeof p.workspace_id === 'string' && this.workspaceDirs.get(p.workspace_id).length) {",
		"const p = list.find(x => x.workspace_id === workspaceId && typeof x.cwd === 'string' && x.cwd);",
		"if (!cwd) throw new HerdrRpcError('invalid_params', 'A worktree needs the folder of a git repository.');",
		"const kept = this.worktrees.get(wsId, folder?.cwd ?? cwd);",
		"base = asked === undefined ? (kept?.base ?? null) : normalizeBase(asked);",
		"if (err instanceof WorktreeError) throw new HerdrRpcError(err.code === 'invalid_params' ? 'invalid_params' : 'worktree_failed', err.message);",
		"const label = method === 'workspace.create' && !(typeof params.label === 'string' && params.label.trim()) ? path.basename(cwd.replace(/[\\\\/]+$/, '')) : null;",
		"this.worktrees.set(id, { on: true, base }, method === 'workspace.create' ? cwd : (folder?.cwd ?? cwd));",
		"console.log(`[herdr] ${method} in worktree ${made.path} (${made.branch})`);",
		"const r = (await this.toBackend('pane.get', { pane_id: paneId }, 5_000)) as { pane?: { workspace_id?: unknown } } | null;",
		"(method === 'workspace.create' && (backend === 'hc' || (on.core && backend !== 'herdr' && !(on.herdr && this.tuiFirst())))) ||",
		"(method === 'ping' && (backend === 'hc' || (!on.herdr && on.core)));",
		"return method === 'agent.prompt' ? out.then(r => this.promptWent(r, String(p.text ?? ''), timeoutMs)) : out;",
		"const known = (a: unknown) => a === 'claude' || a === 'codex';",
		"if (!pane || (!known(agent?.agent) && !known(agent?.display_agent))) return result;",
		"more.worktree_setting = this.worktrees.get(id, folder.cwd) ?? { on: false, base: null };",
		"return machineOf(address) ? address : null;",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("index.ts no longer has %q", want)
		}
	}
}
