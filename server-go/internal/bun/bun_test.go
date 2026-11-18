package bun

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
)

// TestMain makes the test binary its own fake bun: `bun run <script>`
// runs a script of one command per line (works on every OS, so the
// Windows Job Object kill is exercised too).
func TestMain(m *testing.M) {
	if len(os.Args) == 3 && os.Args[1] == "run" {
		fakeBun(os.Args[2])
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func fakeBun(script string) {
	f, err := os.Open(script)
	if err != nil {
		os.Exit(90)
	}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		cmd, arg, _ := strings.Cut(sc.Text(), " ")
		switch cmd {
		case "out":
			fmt.Fprintln(os.Stdout, arg)
		case "err":
			fmt.Fprintln(os.Stderr, arg)
		case "raw": // bytes split across writes
			for _, b := range []byte(arg) {
				os.Stdout.Write([]byte{b})
				time.Sleep(5 * time.Millisecond)
			}
		case "env": // a variable's value
			fmt.Fprintln(os.Stdout, arg+"="+os.Getenv(arg))
		case "pwd":
			wd, _ := os.Getwd()
			fmt.Fprintln(os.Stdout, wd)
		case "sleep":
			d, _ := time.ParseDuration(arg)
			time.Sleep(d)
		case "exit":
			n, _ := strconv.Atoi(arg)
			os.Exit(n)
		case "child": // a grandchild that appends to arg until it is killed
			child := filepath.Join(filepath.Dir(script), "child.js")
			_ = os.WriteFile(child, []byte("tick "+arg+"\n"), 0o644)
			c := exec.Command(os.Args[0], "run", child)
			if c.Start() != nil {
				os.Exit(91)
			}
		case "tick":
			for {
				if fh, err := os.OpenFile(arg, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644); err == nil {
					fh.Write([]byte("."))
					fh.Close()
				}
				time.Sleep(20 * time.Millisecond)
			}
		}
	}
}

func newSandbox(t *testing.T) *Sandbox {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	tmp := t.TempDir()
	s := &Sandbox{
		BunPath: func(context.Context) (string, error) { return exe, nil },
		TempDir: func() string { return tmp },
	}
	t.Cleanup(func() {
		s.Close()
		waitFor(t, func() bool { s.mu.Lock(); defer s.mu.Unlock(); return len(s.active) == 0 })
	})
	return s
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// finished waits for id's result and returns the session.
func finished(t *testing.T, s *Sandbox, id string) *jsonx.Object {
	t.Helper()
	var o *jsonx.Object
	waitFor(t, func() bool { o = s.session(id); return o != nil && o.Has("result") })
	return o
}

func run(t *testing.T, s *Sandbox, code string, timeout float64) string {
	t.Helper()
	id, err := s.execute(context.Background(), code, "javascript", timeout)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestInstall(t *testing.T) {
	reg := router.New("")
	Register(reg, &Sandbox{})
	for _, body := range []string{"", "{}", `{"x":1}`} {
		got := routetest.Obj(t, reg, "POST", "/api/bun/install", body, 200)
		if s := string(jsonx.Marshal(got)); s != `{"success":true,"message":"Bun is bundled with the application"}` {
			t.Fatalf("body %q: %s", body, s)
		}
	}
	if _, err := routetest.Do(t, reg, "POST", "/api/bun/install", "{bad"); !errors.Is(err, httpx.ErrDefer) {
		t.Fatalf("malformed body: %v, want defer", err)
	}
}

func TestStatusAndValidation(t *testing.T) {
	path, bridgeErr := "", error(nil)
	s := &Sandbox{BunPath: func(context.Context) (string, error) { return path, bridgeErr }, TempDir: t.TempDir}
	reg := router.New("")
	Register(reg, s)
	if got := jsonx.MarshalString(routetest.Obj(t, reg, "GET", "/api/bun/status", "", 200)); got != `{"installed":false}` {
		t.Fatal(got)
	}
	path = "/opt/bun"
	if got := jsonx.MarshalString(routetest.Obj(t, reg, "GET", "/api/bun/status", "", 200)); got != `{"installed":true,"path":"/opt/bun"}` {
		t.Fatal(got)
	}
	bridgeErr = errors.New("down")
	if _, err := routetest.Do(t, reg, "GET", "/api/bun/status", ""); !errors.Is(err, httpx.ErrDefer) {
		t.Fatalf("bridge error: %v", err)
	}
	for _, body := range []string{`{}`, `{"code":""}`, `{"code":5}`, `{"code":["x"]}`} {
		if got := jsonx.MarshalString(routetest.Obj(t, reg, "POST", "/api/bun/execute", body, 400)); got != `{"error":"Code is required"}` {
			t.Fatalf("%s: %s", body, got)
		}
	}
	for _, body := range []string{``, `{bad`, `[1]`, `{"code":"\ud800"}`, "{\"code\":\"\xff\"}", `{"code":"x","timeout":1e999}`} {
		if _, err := routetest.Do(t, reg, "POST", "/api/bun/execute", body); !errors.Is(err, httpx.ErrDefer) {
			t.Fatalf("%q: %v, want defer", body, err)
		}
	}
	// The bridge fails: Node runs it.
	if _, err := routetest.Do(t, reg, "POST", "/api/bun/execute", `{"code":"x"}`); !errors.Is(err, httpx.ErrDefer) {
		t.Fatalf("bridge error: %v", err)
	}
	bridgeErr, path = nil, ""
	if got := jsonx.MarshalString(routetest.Obj(t, reg, "POST", "/api/bun/execute", `{"code":"x"}`, 500)); got != `{"error":"Bun runtime not found"}` {
		t.Fatal(got)
	}
	path = "bun" // relative: Node resolves it differently
	if _, err := routetest.Do(t, reg, "POST", "/api/bun/execute", `{"code":"x"}`); !errors.Is(err, httpx.ErrDefer) {
		t.Fatalf("relative path: %v", err)
	}
	// Ids Go does not know are Node's.
	for _, m := range []string{"GET", "DELETE"} {
		if _, err := routetest.Do(t, reg, m, "/api/bun/executions/exec-1-abc", ""); !errors.Is(err, httpx.ErrDefer) {
			t.Fatalf("%s unknown: %v", m, err)
		}
	}
}

func TestExecute(t *testing.T) {
	s := newSandbox(t)
	reg := router.New("")
	Register(reg, s)
	o := routetest.Obj(t, reg, "POST", "/api/bun/execute", `{"code":"out hi\nerr oops\nraw é€😀\nexit 3\n","language":"python"}`, 200)
	id, _ := o.Val("executionId").(string)
	if !strings.HasPrefix(id, "exec-") {
		t.Fatal(jsonx.MarshalString(o))
	}
	sess := finished(t, s, id)
	res, _ := jsonx.AsObject(sess.Val("result"))
	if sess.Val("status") != "error" || res.Val("exitCode") != float64(3) || res.Val("success") != false ||
		res.Val("stdout") != "hi\né€😀" || res.Val("stderr") != "oops\n" || res.Has("error") {
		t.Fatal(jsonx.MarshalString(sess))
	}
	keys := strings.Join(sess.Keys(), ",")
	if keys != "id,status,startTime,endTime,result" || strings.Join(res.Keys(), ",") != "success,stdout,stderr,exitCode,duration" {
		t.Fatal(keys, res.Keys())
	}
	got := routetest.Obj(t, reg, "GET", "/api/bun/executions/"+id, "", 200)
	if jsonx.MarshalString(got) != jsonx.MarshalString(sess) {
		t.Fatal(jsonx.MarshalString(got))
	}
	if got := jsonx.MarshalString(routetest.Obj(t, reg, "DELETE", "/api/bun/executions/"+id, "", 404)); got != `{"error":"Execution not found or already completed"}` {
		t.Fatal(got)
	}
	// The temp dir is gone; the script was a .ts (language falls back).
	entries, _ := os.ReadDir(filepath.Join(s.tempDir(), "bun-sandbox"))
	if len(entries) != 0 {
		t.Fatalf("temp dirs left: %v", entries)
	}

	ok := finished(t, s, run(t, s, "out done\n", 30000))
	if ok.Val("status") != "completed" {
		t.Fatal(jsonx.MarshalString(ok))
	}
}

func TestTimeout(t *testing.T) {
	s := newSandbox(t)
	sess := finished(t, s, run(t, s, "out start\nsleep 60s\n", 200))
	res, _ := jsonx.AsObject(sess.Val("result"))
	if sess.Val("status") != "timeout" || res.Val("error") != "Execution timed out after 200ms" || res.Val("exitCode") != float64(-1) || res.Val("success") != false {
		t.Fatal(jsonx.MarshalString(sess))
	}
	if strings.Join(res.Keys(), ",") != "success,stdout,stderr,exitCode,duration,error" {
		t.Fatal(res.Keys())
	}
}

// TestCancelKillsTree: a cancel stops bun and what bun started.
func TestCancelKillsTree(t *testing.T) {
	s := newSandbox(t)
	reg := router.New("")
	Register(reg, s)
	ticks := filepath.Join(t.TempDir(), "ticks")
	id := run(t, s, "child "+ticks+"\nsleep 60s\n", 30000)
	waitFor(t, func() bool { fi, err := os.Stat(ticks); return err == nil && fi.Size() > 2 })
	if got := jsonx.MarshalString(routetest.Obj(t, reg, "DELETE", "/api/bun/executions/"+id, "", 200)); got != `{"cancelled":true}` {
		t.Fatal(got)
	}
	sess := finished(t, s, id)
	res, _ := jsonx.AsObject(sess.Val("result"))
	if sess.Val("status") != "cancelled" || res.Val("error") != "Process terminated by signal: SIGTERM" || res.Val("exitCode") != float64(-1) {
		t.Fatal(jsonx.MarshalString(sess))
	}
	size := func() int64 { fi, _ := os.Stat(ticks); return fi.Size() }
	time.Sleep(200 * time.Millisecond)
	before := size()
	time.Sleep(300 * time.Millisecond)
	if after := size(); after != before {
		t.Fatalf("grandchild still running: %d -> %d", before, after)
	}
}

func TestClose(t *testing.T) {
	s := newSandbox(t)
	id := run(t, s, "sleep 60s\n", 30000)
	s.Close()
	sess := finished(t, s, id)
	if sess.Val("status") != "cancelled" {
		t.Fatal(jsonx.MarshalString(sess))
	}
}

func TestWS(t *testing.T) {
	s := newSandbox(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := strings.TrimPrefix(r.URL.Path, WSPrefix)
		if !s.Owns(id) {
			http.NotFound(w, r)
			return
		}
		s.ServeWS(w, r, id)
	}))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	dial := func(id string) *websocket.Conn {
		c, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http")+WSPrefix+id, nil)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	read := func(c *websocket.Conn) string {
		_, b, err := c.Read(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	// stdout and stderr are two pipes: the pause keeps their frames in order.
	id := run(t, s, "sleep 300ms\nout one\nsleep 200ms\nerr two\n", 30000)
	c := dial(id)
	if got := read(c); got != `{"type":"stdout","data":"one\n"}` {
		t.Fatal(got)
	}
	if got := read(c); got != `{"type":"stderr","data":"two\n"}` {
		t.Fatal(got)
	}
	exit := read(c)
	if !strings.HasPrefix(exit, `{"type":"exit","data":"{\"success\":true,\"stdout\":\"one\\n\",\"stderr\":\"two\\n\",\"exitCode\":0,\"duration\":`) {
		t.Fatal(exit)
	}
	// The socket stays open after the exit.
	rctx, rcancel := context.WithTimeout(ctx, 200*time.Millisecond)
	if _, _, err := c.Read(rctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("socket after exit: %v", err)
	}
	rcancel()
	// A finished execution answers its exit straight away.
	c2 := dial(id)
	if got := read(c2); got != exit {
		t.Fatalf("late socket: %s", got)
	}
	_ = c2.Close(websocket.StatusNormalClosure, "")
	if s.Owns("exec-0-00000000") {
		t.Fatal("unknown id owned")
	}
}

func TestCompletePrefix(t *testing.T) {
	for _, c := range []struct {
		in   string
		want int
	}{{"", 0}, {"ab", 2}, {"a\xc3", 1}, {"a\xc3\xa9", 3}, {"\xe2\x82", 0}, {"\xe2\x82\xac", 3}, {"\xf0\x9f\x98", 0}, {"\xf0\x9f\x98\x80", 4}, {"\xff", 1}, {"\x80\x80\x80\x80", 4}} {
		if got := completePrefix([]byte(c.in)); got != c.want {
			t.Errorf("%q: %d, want %d", c.in, got, c.want)
		}
	}
}

// TestSweepFreesExpired: the periodic sweep (Node's cleanupOldSessions every
// 30 minutes) frees a session that ended more than an hour ago without
// anything looking it up, and keeps a recent one and a running one.
func TestSweepFreesExpired(t *testing.T) {
	s := &Sandbox{sweepEvery: 20 * time.Millisecond}
	s.mu.Lock()
	s.init()
	old := nowMS() - (sessionTTL + time.Minute).Milliseconds()
	s.done["exec-old"] = &session{id: "exec-old", status: "completed", startTime: old - 5, endTime: old}
	s.done["exec-new"] = &session{id: "exec-new", status: "completed", startTime: nowMS() - 5, endTime: nowMS()}
	s.mu.Unlock()
	defer s.Close()

	waitFor(t, func() bool {
		s.mu.Lock()
		defer s.mu.Unlock()
		_, ok := s.done["exec-old"]
		return !ok
	})
	s.mu.Lock()
	_, kept := s.done["exec-new"]
	s.mu.Unlock()
	if !kept {
		t.Fatal("the sweep dropped a session that ended just now")
	}

	s.Close()
	s.mu.Lock()
	stopped := s.stopSweep == nil && s.closed
	s.mu.Unlock()
	if !stopped {
		t.Fatal("Close left the sweeper running")
	}
}

// Run is executeAndWait with run_script's workingDirectory and env.
func TestRunWorkDirEnv(t *testing.T) {
	s := newSandbox(t)
	wd := t.TempDir()
	t.Setenv("ALMA_PTC_TOKEN", "from-server")
	res, err := s.Run(context.Background(), RunConfig{
		Code: "env ALMA_PTC_TOKEN\nenv ALMA_BIN\nenv TERM\npwd\nerr e\nexit 2\n", Language: "typescript", Timeout: 10000, WorkDir: wd,
		Env: map[string]string{"ALMA_PTC_TOKEN": "tok", "ALMA_BIN": "/x/alma", "TERM": "dumb"},
	})
	if err != nil {
		t.Fatal(err)
	}
	real, _ := filepath.EvalSymlinks(wd)
	want := "ALMA_PTC_TOKEN=tok\nALMA_BIN=/x/alma\nTERM=dumb\n"
	if out := res.Val("stdout").(string); out != want+wd+"\n" && out != want+real+"\n" {
		t.Fatalf("stdout %q", out)
	}
	if res.Val("success") != false || res.Val("exitCode") != float64(2) || res.Val("stderr") != "e\n" || res.Has("error") {
		t.Fatalf("result %s", jsonx.Marshal(res))
	}
	// No workDir: the execution's temp dir.
	res, err = s.Run(context.Background(), RunConfig{Code: "pwd\n", Language: "javascript", Timeout: 10000})
	if err != nil {
		t.Fatal(err)
	}
	if out := res.Val("stdout").(string); !strings.Contains(out, "bun-sandbox") || res.Val("success") != true {
		t.Fatalf("result %s", jsonx.Marshal(res))
	}
}

func TestRunTimeoutAbortSpawnError(t *testing.T) {
	s := newSandbox(t)
	res, err := s.Run(context.Background(), RunConfig{Code: "out a\nsleep 5s\n", Language: "javascript", Timeout: 300})
	if err != nil {
		t.Fatal(err)
	}
	if res.Val("error") != "Execution timed out after 300ms" || res.Val("exitCode") != float64(-1) || res.Val("success") != false || res.Val("stdout") != "a\n" {
		t.Fatalf("timeout %s", jsonx.Marshal(res))
	}

	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(300*time.Millisecond, cancel)
	start := time.Now()
	res, err = s.Run(ctx, RunConfig{Code: "sleep 5s\n", Language: "javascript", Timeout: 10000})
	if err != nil {
		t.Fatal(err)
	}
	if time.Since(start) > 4*time.Second || res.Val("success") != false || !strings.HasPrefix(jsonx.ToString(res.Val("error")), "Process terminated by signal: ") {
		t.Fatalf("abort %s", jsonx.Marshal(res))
	}

	// A working directory that is not there: Node's 'error' result.
	missing := filepath.Join(t.TempDir(), "gone")
	res, err = s.Run(context.Background(), RunConfig{Code: "out a\n", Language: "javascript", Timeout: 10000, WorkDir: missing})
	if err != nil {
		t.Fatal(err)
	}
	exe, _ := os.Executable()
	msg := "spawn " + exe + " ENOENT"
	if res.Val("error") != msg || res.Val("stderr") != "\n"+msg || res.Val("stdout") != "" || res.Val("exitCode") != float64(-1) {
		t.Fatalf("spawn error %s", jsonx.Marshal(res))
	}

	none := &Sandbox{BunPath: func(context.Context) (string, error) { return "", nil }}
	if _, err := none.Run(context.Background(), RunConfig{Code: "x", Timeout: 1}); !errors.Is(err, ErrNoBun) {
		t.Fatalf("no bun: %v", err)
	}
}
