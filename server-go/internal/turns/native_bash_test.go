//go:build !windows

package turns

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/ai"
	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/ai/provider"
	"github.com/yetone/alma/server-go/internal/nodebridge"
)

type fakeBash struct {
	*fakeBridge
	mu   sync.Mutex
	ops  []nodebridge.TurnBashRequest
	gate func(nodebridge.TurnBashRequest) *nodebridge.TurnBashResponse
}

func (f *fakeBash) TurnBash(_ context.Context, req nodebridge.TurnBashRequest) (*nodebridge.TurnBashResponse, error) {
	f.mu.Lock()
	f.ops = append(f.ops, req)
	gate := f.gate
	f.mu.Unlock()
	switch req.Op {
	case "gate":
		if gate != nil {
			return gate(req), nil
		}
		return &nodebridge.TurnBashResponse{Allowed: true}, nil
	case "end":
		return &nodebridge.TurnBashResponse{InjectedParts: []byte(`[]`)}, nil
	case "filter":
		out := make([]string, len(req.Texts))
		for i, t := range req.Texts {
			var keep []string
			for _, l := range strings.Split(t, "\n") {
				if strings.Contains(strings.ToLower(l), strings.ToLower(req.Filter)) {
					keep = append(keep, l)
				}
			}
			out[i] = strings.Join(keep, "\n")
		}
		return &nodebridge.TurnBashResponse{Texts: out}, nil
	}
	return &nodebridge.TurnBashResponse{}, nil
}

func (f *fakeBash) opsOf(op string) []nodebridge.TurnBashRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []nodebridge.TurnBashRequest
	for _, r := range f.ops {
		if r.Op == op {
			out = append(out, r)
		}
	}
	return out
}

func newBashTestTurn(t *testing.T) (*turn, *fakeBash, string) {
	t.Helper()
	root := t.TempDir()
	b := &fakeBash{fakeBridge: newFakeBridge()}
	tr := &turn{r: &Runner{Bridge: b}, p: &nodebridge.TurnPrepareResponse{TurnID: "turn1", ThreadID: "thread1",
		NativeTools: &nodebridge.TurnNativeTools{Root: root, TurnMCPDirect: nodebridge.TurnMCPDirect{TimeoutMs: 300000, LongTimeoutMs: 600000, MaxTimeoutMs: 600000},
			Bash: &nodebridge.TurnNativeBash{Shell: "/bin/bash", ShellArgs: []string{"-c"}, Env: map[string]string{"PATH": os.Getenv("PATH"), "HOME": root}, ScratchDir: root}}},
		modelOutputs: map[string]*provider.ToolResultOutput{}, approvals: map[string]*jsjson.Object{}}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	tr.ctx, tr.cancel = ctx, cancel
	return tr, b, root
}

func bashIn(kv ...any) *jsjson.Object {
	o := jsjson.NewObject()
	for i := 0; i < len(kv); i += 2 {
		o.Set(kv[i].(string), kv[i+1])
	}
	return o
}

func runNative(t *testing.T, tr *turn, kind string, in *jsjson.Object) (any, error) {
	t.Helper()
	v, handled, err := tr.execNative(nodebridge.TurnTool{Name: kind, Native: &nodebridge.TurnNativeTool{Kind: kind}}, in, ai.ToolExecutionOptions{ToolCallID: "call_" + kind, Ctx: tr.ctx})
	if !handled {
		t.Fatalf("%s not handled natively", kind)
	}
	return v, err
}

func TestNativeBashForeground(t *testing.T) {
	tr, b, root := newBashTestTurn(t)
	v, err := runNative(t, tr, "Bash", bashIn("command", `echo out; echo err >&2; echo "$ALMA_THREAD_ID $ALMA_TOOL_CALL_ID $CI"; exit 3`, "description", "d"))
	if err != nil {
		t.Fatal(err)
	}
	o := v.(*jsjson.Object)
	want := "stdout,stderr,stdoutComplete,stderrComplete,exitCode,durationMs,timedOut,cwd,background"
	if got := strings.Join(o.Keys(), ","); got != want {
		t.Fatalf("keys %s", got)
	}
	if o.GetString("stdout") != "out\nthread1 call_Bash \n" || o.GetString("stderr") != "err\n" || o.GetString("cwd") != root {
		t.Fatalf("result %s", jsjson.MarshalString(o))
	}
	if c, _ := o.Get("exitCode"); c != float64(3) {
		t.Fatalf("exitCode %v", c)
	}
	// '>&2' has no write target, so Node's gate is asked. The streamed
	// output reached Node; end ran.
	if len(b.opsOf("gate")) != 1 || len(b.opsOf("end")) != 1 {
		t.Fatalf("ops %+v", b.ops)
	}
	var streamed strings.Builder
	for _, r := range b.opsOf("stream") {
		streamed.WriteString(r.Stdout)
	}
	if !strings.Contains(streamed.String(), "out\n") {
		t.Fatalf("streamed %q", streamed.String())
	}
}

func TestNativeBashGate(t *testing.T) {
	tr, b, _ := newBashTestTurn(t)
	b.gate = func(nodebridge.TurnBashRequest) *nodebridge.TurnBashResponse {
		return &nodebridge.TurnBashResponse{Error: "User denied", ApprovalDecision: []byte(`{"approved":false}`)}
	}
	_, err := runNative(t, tr, "Bash", bashIn("command", "rm -rf x", "description", "d"))
	if err == nil || err.Error() != "User denied" {
		t.Fatalf("err %v", err)
	}
	if tr.approvals["call_Bash"] == nil || len(tr.rearview) != 1 || tr.rearview[0].Mark != rearviewFail {
		t.Fatalf("approvals %v rearview %v", tr.approvals, tr.rearview)
	}
	b.gate = func(nodebridge.TurnBashRequest) *nodebridge.TurnBashResponse {
		return &nodebridge.TurnBashResponse{Aborted: true, Error: "Generation stopped"}
	}
	_, err = runNative(t, tr, "Bash", bashIn("command", "rm -rf x", "description", "d"))
	if err == nil || err.Error() != "Generation stopped" || tr.ctx.Err() == nil {
		t.Fatalf("err %v ctx %v", err, tr.ctx.Err())
	}
}

func TestNativeBashTimeoutAndAbort(t *testing.T) {
	tr, _, _ := newBashTestTurn(t)
	v, err := runNative(t, tr, "Bash", bashIn("command", "sleep 5", "description", "d", "timeout", float64(200)))
	if err != nil {
		t.Fatal(err)
	}
	o := v.(*jsjson.Object)
	if c, _ := o.Get("exitCode"); c != float64(124) {
		t.Fatalf("exitCode %v", c)
	}
	if to, _ := o.Get("timedOut"); to != true {
		t.Fatal("not timed out")
	}

	ctx, cancel := context.WithCancel(context.Background())
	go func() { time.Sleep(200 * time.Millisecond); cancel() }()
	sp := newBashSpawn(tr.p.NativeTools.Bash, tr.p.NativeTools.Root, "sleep 5", nil)
	res, err := runBashForeground(ctx, sp, bashFgOpts{timeout: time.Minute, explicit: true})
	if err != nil {
		t.Fatal(err)
	}
	if res.exitCode != 125 || !res.timedOut || !strings.HasSuffix(res.stderr, "the caller aborted (generation stopped or the requesting sandbox timed out)") {
		t.Fatalf("%+v", res)
	}
}

func TestNativeBashStallAndPromote(t *testing.T) {
	tr, b, _ := newBashTestTurn(t)
	defer func(a, s, c time.Duration) { bashAutoPromote, bashStall, bashStallCheck = a, s, c }(bashAutoPromote, bashStall, bashStallCheck)
	bashAutoPromote, bashStall, bashStallCheck = time.Hour, 150*time.Millisecond, 50*time.Millisecond
	sp := newBashSpawn(tr.p.NativeTools.Bash, tr.p.NativeTools.Root, "sleep 5", nil)
	res, err := runBashForeground(context.Background(), sp, bashFgOpts{timeout: time.Minute})
	if err != nil || res.exitCode != 125 || !strings.Contains(res.stderr, "no output for 90s") {
		t.Fatalf("%+v %v", res, err)
	}

	bashAutoPromote, bashStall = 200*time.Millisecond, time.Hour
	v, err := runNative(t, tr, "Bash", bashIn("command", "echo first; sleep 0.6; echo second", "description", "d"))
	if err != nil {
		t.Fatal(err)
	}
	o := v.(*jsjson.Object)
	if bg, _ := o.Get("background"); bg != true || !strings.HasPrefix(o.GetString("description"), "[auto-promoted to background after ") {
		t.Fatalf("%s", jsjson.MarshalString(o))
	}
	id := o.GetString("bash_id")
	out, err := runNative(t, tr, "BashOutput", bashIn("bash_id", id))
	if err != nil {
		t.Fatal(err)
	}
	r := out.(*jsjson.Object)
	if r.GetString("stdout") != "first\nsecond\n" {
		t.Fatalf("%s", jsjson.MarshalString(r))
	}
	if run, _ := r.Get("running"); run != false {
		t.Fatal("still running")
	}
	time.Sleep(100 * time.Millisecond)
	done, consumed := b.opsOf("done"), b.opsOf("consumed")
	if len(done) != 1 || len(consumed) != 1 || consumed[0].ID != id {
		t.Fatalf("done %v consumed %v", done, consumed)
	}
	c := done[0].Completion.(*jsjson.Object)
	if ok, _ := c.Get("ok"); ok != true || c.GetString("threadId") != "thread1" {
		t.Fatalf("completion %s", jsjson.MarshalString(c))
	}
}

func TestNativeBashBackgroundKillAndFilter(t *testing.T) {
	tr, b, root := newBashTestTurn(t)
	v, err := runNative(t, tr, "Bash", bashIn("command", "echo alpha; echo beta; sleep 30", "description", "bg", "run_in_background", true))
	if err != nil {
		t.Fatal(err)
	}
	o := v.(*jsjson.Object)
	want := "bash_id,command,description,background,startedAt,status,completed,notice"
	if got := strings.Join(o.Keys(), ","); got != want {
		t.Fatalf("keys %s", got)
	}
	id := o.GetString("bash_id")
	time.Sleep(300 * time.Millisecond)
	out, err := runNative(t, tr, "BashOutput", bashIn("bash_id", id, "block", false, "filter", "BET"))
	if err != nil {
		t.Fatal(err)
	}
	r := out.(*jsjson.Object)
	want = "bash_id,stdout,stderr,stdoutTruncated,stderrTruncated,running,exitCode,signal,startedAt,finishedAt,timedOut"
	if got := strings.Join(r.Keys(), ","); got != want || r.GetString("stdout") != "beta" {
		t.Fatalf("%s", jsjson.MarshalString(r))
	}
	k, err := runNative(t, tr, "KillShell", bashIn("shell_id", id))
	if err != nil {
		t.Fatal(err)
	}
	if jsjson.MarshalString(k) != `{"shell_id":"`+id+`","killed":true,"signal":"SIGTERM"}` {
		t.Fatalf("%s", jsjson.MarshalString(k))
	}
	out, _ = runNative(t, tr, "BashOutput", bashIn("bash_id", id, "timeout", float64(5000)))
	r = out.(*jsjson.Object)
	if sig, _ := r.Get("signal"); sig != "SIGTERM" {
		t.Fatalf("%s", jsjson.MarshalString(r))
	}
	k, _ = runNative(t, tr, "KillShell", bashIn("shell_id", id))
	if jsjson.MarshalString(k) != `{"shell_id":"`+id+`","killed":false,"signal":"SIGTERM"}` {
		t.Fatalf("%s", jsjson.MarshalString(k))
	}
	// A killed shell does not resume the thread.
	time.Sleep(100 * time.Millisecond)
	if len(b.opsOf("done")) != 0 {
		t.Fatalf("done %v", b.opsOf("done"))
	}
	// An id Go does not own goes to Node.
	_, handled, _ := tr.execNative(nodebridge.TurnTool{Name: "KillShell", Native: &nodebridge.TurnNativeTool{Kind: "KillShell"}}, bashIn("shell_id", "nope"), ai.ToolExecutionOptions{ToolCallID: "c"})
	if handled {
		t.Fatal("unknown shell handled")
	}
	_ = root
}

func TestBashAnalyzer(t *testing.T) {
	root := "/work/proj"
	for cmd, skip := range map[string]bool{
		"ls -la":                     true,
		"  git status ":              true,
		"cat a > out.txt":            true,
		"cat a > /etc/passwd":        false,
		"echo hi > ~/x":              false,
		"echo hi > $HOME/x":          false,
		"grep x f >> logs/a.log":     true,
		"rm -rf /":                   false,
		"git push":                   false,
		"npm run build":              false, // the AI analysis decides
		"echo a 2>&1":                false, // a '>' write with no target
		"sed -i 's/a/b/' src/x.ts":   false,
		"cat x ":                     true,
		"ls ../other > ../other/out": false,
	} {
		if got := bashSkipsGate(cmd, root); got != skip {
			t.Errorf("bashSkipsGate(%q) = %v, want %v", cmd, got, skip)
		}
	}
}

func TestRtkApply(t *testing.T) {
	cfg := &nodebridge.TurnNativeRtk{Prefix: "rtk ", DBPath: "/db"}
	for cmd, want := range map[string]string{
		"git status":                "rtk git status",
		"  FOO=1 git log  ":         "FOO=1 rtk git log",
		"git status | head":         "git status | head",
		"./git status":              "./git status",
		"make":                      "make",
		`A="x y" git log`:           `A="x y" git log`,
		"rtk git status":            "rtk git status",
		"cargo test -- --nocapture": "rtk cargo test -- --nocapture",
	} {
		if got := rtkApply(cfg, cmd); got != want {
			t.Errorf("rtkApply(%q) = %q, want %q", cmd, got, want)
		}
	}
	if !rtkPrefixed(cfg, "FOO=1 rtk git log") || rtkPrefixed(cfg, "git log") || rtkApply(nil, "git log") != "git log" {
		t.Fatal("rtkPrefixed")
	}
}

func TestClipOutputForModel(t *testing.T) {
	s := strings.Repeat("a", 9000) + strings.Repeat("m\n", 5000) + strings.Repeat("z", 21000)
	got, elided := clipOutputForModel(s)
	if elided != 10000 || !strings.HasPrefix(got, strings.Repeat("a", 9000)+"\n\n... [10000 characters (5000 lines) elided") || !strings.HasSuffix(got, "] ...\n\n"+strings.Repeat("z", 21000)) {
		t.Fatalf("elided %d %q", elided, got[8990:9100])
	}
	if v, n := clipOutputForModel("short"); v != "short" || n != 0 {
		t.Fatal("short")
	}
	v, _, tr := appendWithLimit(strings.Repeat("x", bashOutputLimit), bashOutputLimit, "yz")
	if !tr || utf16Len(v) != bashOutputLimit || !strings.HasSuffix(v, "xyz") {
		t.Fatal("appendWithLimit")
	}
	if bashPathInWorkspace("a/../../b", "/w") || !bashPathInWorkspace("/w/", "/w") {
		t.Fatal("path")
	}
	_ = filepath.Join
}
