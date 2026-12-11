package bun

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// Sandbox is electron/bunSandbox.ts for the executions started through
// POST /api/bun/execute (B33). Each one's id, session, output stream
// (/ws/bun/<id>) and child live here. The in-process PTC tool keeps
// running its own executions in Node's bunSandbox; ids are random, so a
// lookup that misses here goes to Node, which knows the rest.
//
// Unlike Node, which signals only bun itself, a timeout or a cancel stops
// bun's whole process tree (a process group on Unix, a Job Object on
// Windows), and Close stops every execution still running when the server
// exits.
type Sandbox struct {
	// BunPath is resolveBunPath() (Node's, through the bridge): "" when
	// there is no bun.
	BunPath func(ctx context.Context) (string, error)
	// TempDir is os.tmpdir(); nil means os.TempDir.
	TempDir func() string

	mu     sync.Mutex
	active map[string]*execution
	done   map[string]*session
	// sweepEvery is the cleanupOldSessions interval (0: sweepInterval).
	sweepEvery time.Duration
	stopSweep  chan struct{}
	closed     bool
}

// session is a BunExecutionSession.
type session struct {
	id        string
	status    string
	startTime int64
	endTime   int64 // 0: not yet
	result    *jsonx.Object
}

func (s *session) obj() *jsonx.Object {
	o := jsonx.NewObject()
	o.Set("id", s.id)
	o.Set("status", s.status)
	o.Set("startTime", float64(s.startTime))
	if s.endTime != 0 {
		o.Set("endTime", float64(s.endTime))
	}
	if s.result != nil {
		o.Set("result", s.result)
	}
	return o
}

type execution struct {
	sess    *session
	cmd     *exec.Cmd
	tree    *procTree
	tempDir string
	timeout float64 // config.timeout ?? 30000, as given

	killed   bool // child.killed: a signal was sent
	exited   bool
	timer    *time.Timer
	stdout   []byte
	stderr   []byte
	outCarry []byte
	errCarry []byte
	subs     map[*subscriber]struct{}
	done     chan struct{} // closed once sess.result is set
}

// sessionTTL is cleanupOldSessions' hour. Like Node, a sweep every 30
// minutes frees the expired sessions; a lookup between two sweeps also
// treats an expired one as gone.
const sessionTTL = time.Hour

// sweepInterval is Node's setInterval(cleanupOldSessions, 30 * 60 * 1000).
const sweepInterval = 30 * time.Minute

// killGrace is the SIGKILL that follows SIGTERM.
const killGrace = 5 * time.Second

// waitDelay is how long the output pipes may stay open after bun exits
// (a grandchild holding them); Node reports the exit without waiting.
const waitDelay = 250 * time.Millisecond

func nowMS() int64 { return time.Now().UnixMilli() }

func randHex() string {
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func (s *Sandbox) tempDir() string {
	if s.TempDir != nil {
		return s.TempDir()
	}
	return os.TempDir()
}

// init makes the maps and starts the sweeper; s.mu is held.
func (s *Sandbox) init() {
	if s.active == nil {
		s.active = map[string]*execution{}
		s.done = map[string]*session{}
	}
	if s.stopSweep == nil && !s.closed {
		every := s.sweepEvery
		if every <= 0 {
			every = sweepInterval
		}
		stop := make(chan struct{})
		s.stopSweep = stop
		go s.sweeper(every, stop)
	}
}

func (s *Sandbox) sweeper(every time.Duration, stop <-chan struct{}) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-stop:
			return
		case <-t.C:
			s.sweep()
		}
	}
}

// sweep is cleanupOldSessions: every finished session that ended more than
// an hour ago is dropped.
func (s *Sandbox) sweep() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, sess := range s.done {
		if expired(sess) {
			delete(s.done, id)
		}
	}
}

func expired(sess *session) bool {
	return time.Since(time.UnixMilli(sess.endTime)) > sessionTTL
}

// buildEnv is BunSandbox.buildEnv: the variables Node passes, undefined
// ones left out.
func buildEnv() []string {
	var env []string
	add := func(k string, v string, ok bool) {
		if ok {
			env = append(env, k+"="+v)
		}
	}
	look := func(k string) { v, ok := os.LookupEnv(k); add(k, v, ok) }
	look("PATH")
	look("HOME")
	look("USER")
	look("SHELL")
	if v := os.Getenv("LANG"); v != "" {
		add("LANG", v, true)
	} else {
		add("LANG", "en_US.UTF-8", true)
	}
	add("TERM", "xterm-256color", true)
	if v := os.Getenv("BUN_INSTALL"); v != "" {
		add("BUN_INSTALL", v, true)
	} else {
		home, _ := os.UserHomeDir()
		add("BUN_INSTALL", filepath.Join(home, ".bun"), true)
	}
	if runtime.GOOS == "windows" {
		for _, k := range []string{"USERPROFILE", "APPDATA", "LOCALAPPDATA", "TEMP", "TMP"} {
			look(k)
		}
	}
	return env
}

// errNoBun is execute's 'Bun runtime not found'.
var errNoBun = errors.New("Bun runtime not found")

// errUnsure means Node should run this execution (nothing was started).
var errUnsure = errors.New("bun: defer to Node")

// execute is BunSandbox.execute for the route's config: the execution id.
func (s *Sandbox) execute(ctx context.Context, code, language string, timeout float64) (string, error) {
	id, _, err := s.start(ctx, RunConfig{Code: code, Language: language, Timeout: timeout})
	var se *startError
	if errors.As(err, &se) {
		return "", errUnsure // a spawn that fails: let Node report it
	}
	return id, err
}

// RunConfig is the part of a BunExecutionConfig run_script passes.
type RunConfig struct {
	Code     string
	Language string
	Timeout  float64
	// WorkDir is config.workingDirectory ("": the execution's temp dir).
	WorkDir string
	// Env is config.env, laid over buildEnv's variables.
	Env map[string]string
}

// startError is a spawn that failed (Node's child 'error' event).
type startError struct {
	bunPath string
	err     error
}

// Error is Node's spawn error message.
func (e *startError) Error() string {
	switch {
	case errors.Is(e.err, fs.ErrNotExist):
		return "spawn " + e.bunPath + " ENOENT"
	case errors.Is(e.err, fs.ErrPermission):
		return "spawn " + e.bunPath + " EACCES"
	}
	return e.err.Error()
}

// ErrNoBun is execute's 'Bun runtime not found'; ErrUnsure: a lookup Node
// should make (the bridge failed, or a relative path).
var (
	ErrNoBun  = errNoBun
	ErrUnsure = errUnsure
)

// Path is resolveBunPath().
func (s *Sandbox) Path(ctx context.Context) (string, error) { return s.BunPath(ctx) }

// Run is BunSandbox.executeAndWait: the execution's result. Ending ctx is
// the abort signal (cancelExecution); a result that has not come
// timeout+15s after the start is Node's "process did not exit" one. A spawn
// that fails is a result too, like Node's 'error' handler builds; other
// errors mean nothing ran.
func (s *Sandbox) Run(ctx context.Context, cfg RunConfig) (*jsonx.Object, error) {
	startedAt := nowMS()
	id, ex, err := s.start(ctx, cfg)
	var se *startError
	if errors.As(err, &se) {
		msg := se.Error()
		res := jsonx.NewObject()
		res.Set("success", false)
		res.Set("stdout", "")
		res.Set("stderr", "\n"+msg)
		res.Set("exitCode", float64(-1))
		res.Set("duration", float64(nowMS()-startedAt))
		res.Set("error", msg)
		return res, nil
	}
	if err != nil {
		return nil, err
	}
	hard := time.NewTimer(time.Duration((cfg.Timeout + 15000) * float64(time.Millisecond)))
	defer hard.Stop()
	abort := ctx.Done()
	for {
		select {
		case <-ex.done:
			s.mu.Lock()
			res := ex.sess.result
			s.mu.Unlock()
			return res, nil
		case <-abort:
			abort = nil
			s.cancel(id)
		case <-hard.C:
			s.cancel(id)
			res := jsonx.NewObject()
			res.Set("success", false)
			res.Set("stdout", "")
			res.Set("stderr", "")
			res.Set("exitCode", float64(-1))
			res.Set("duration", float64(nowMS()-startedAt))
			res.Set("error", "Execution timed out after "+jsonx.ToString(cfg.Timeout)+"ms (process did not exit)")
			return res, nil
		}
	}
}

// start is BunSandbox.execute: the execution id, or a *startError when the
// spawn failed.
func (s *Sandbox) start(ctx context.Context, cfg RunConfig) (string, *execution, error) {
	code, language, timeout := cfg.Code, cfg.Language, cfg.Timeout
	bunPath, err := s.BunPath(ctx)
	if err != nil {
		return "", nil, errUnsure
	}
	if bunPath == "" {
		return "", nil, errNoBun
	}
	if !filepath.IsAbs(bunPath) {
		return "", nil, errUnsure // Node would resolve it against the temp dir
	}
	id := "exec-" + jsonx.FormatNumber(float64(nowMS())) + "-" + randHex()
	base := filepath.Join(s.tempDir(), "bun-sandbox")
	if err := os.MkdirAll(base, 0o777); err != nil {
		return "", nil, errUnsure
	}
	dir := filepath.Join(base, "exec-"+jsonx.FormatNumber(float64(nowMS()))+"-"+randHex())
	if err := os.MkdirAll(dir, 0o777); err != nil {
		return "", nil, errUnsure
	}
	ext := "js"
	if language == "typescript" {
		ext = "ts"
	}
	script := filepath.Join(dir, "script."+ext)
	if err := os.WriteFile(script, []byte(code), 0o666); err != nil {
		_ = os.RemoveAll(dir)
		return "", nil, errUnsure
	}

	sess := &session{id: id, status: "pending", startTime: nowMS()}
	cmd := exec.Command(bunPath, "run", script)
	cmd.Dir = dir
	if cfg.WorkDir != "" {
		cmd.Dir = cfg.WorkDir
	}
	cmd.Env = withEnv(buildEnv(), cfg.Env)
	if runtime.GOOS == "windows" { // G296
		cmd.Env = libuvEnv(cmd.Env, os.LookupEnv)
	}
	cmd.WaitDelay = waitDelay
	ex := &execution{sess: sess, cmd: cmd, tempDir: dir, timeout: timeout, subs: map[*subscriber]struct{}{}, done: make(chan struct{})}
	cmd.Stdout = &outWriter{s: s, ex: ex, typ: "stdout"}
	cmd.Stderr = &outWriter{s: s, ex: ex, typ: "stderr"}
	// stdio 'pipe': bun's stdin stays open (and empty) while it runs.
	stdin, err := cmd.StdinPipe()
	if err != nil {
		_ = os.RemoveAll(dir)
		return "", nil, errUnsure
	}
	setProcAttr(cmd)

	s.mu.Lock()
	s.init()
	if err := cmd.Start(); err != nil {
		s.mu.Unlock()
		_ = stdin.Close()
		_ = os.RemoveAll(dir)
		return "", nil, &startError{bunPath: bunPath, err: err}
	}
	ex.tree = newProcTree(cmd)
	s.active[id] = ex
	sess.status = "running"
	// setTimeout's range: anything outside 1..2^31-1 fires after 1ms.
	d := timeout
	if !(d >= 1 && d <= 2147483647) {
		d = 1
	}
	ex.timer = time.AfterFunc(time.Duration(d*float64(time.Millisecond)), func() { s.onTimeout(ex) })
	s.mu.Unlock()

	go s.wait(ex, stdin)
	return id, ex, nil
}

// libuvRequired are libuv's required_vars on Windows: uv_spawn copies each
// from the parent into the child's block when the env given lacks it.
var libuvRequired = []string{"HOMEDRIVE", "HOMEPATH", "LOGONSERVER", "PATH", "SYSTEMDRIVE", "SYSTEMROOT", "TEMP", "USERDOMAIN",
	"USERNAME", "USERPROFILE", "WINDIR"}

// libuvEnv is what Node's spawn on win32 adds to env (G296): the required
// variables it lacks (names compared case-insensitively) that this
// process has.
func libuvEnv(env []string, lookup func(string) (string, bool)) []string {
	have := map[string]bool{}
	for _, kv := range env {
		k, _, _ := strings.Cut(kv, "=")
		have[strings.ToUpper(k)] = true
	}
	for _, k := range libuvRequired {
		if have[k] {
			continue
		}
		if v, ok := lookup(k); ok {
			env = append(env, k+"="+v)
		}
	}
	return env
}

// withEnv is Object.assign(env, extra) on KEY=value pairs.
func withEnv(env []string, extra map[string]string) []string {
	if len(extra) == 0 {
		return env
	}
	out := make([]string, 0, len(env)+len(extra))
	for _, kv := range env {
		k, _, _ := strings.Cut(kv, "=")
		if _, ok := extra[k]; !ok {
			out = append(out, kv)
		}
	}
	keys := make([]string, 0, len(extra))
	for k := range extra {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		out = append(out, k+"="+extra[k])
	}
	return out
}

func (s *Sandbox) onTimeout(ex *execution) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if ex.sess.status != "running" {
		return
	}
	ex.sess.status = "timeout"
	s.signal(ex, sigTerm)
	time.AfterFunc(killGrace, func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if !ex.exited {
			s.signal(ex, sigKill)
		}
	})
}

// signal is child.kill(sig), for the whole tree; s.mu is held.
func (s *Sandbox) signal(ex *execution, sig string) {
	if ex.tree.kill(sig) {
		ex.killed = true
	}
}

// wait is the child's 'exit' handler.
func (s *Sandbox) wait(ex *execution, stdin io.Closer) {
	_ = ex.cmd.Wait()
	_ = stdin.Close()
	code, signal := ex.tree.exitStatus(ex.cmd.ProcessState)
	ex.tree.release()

	s.mu.Lock()
	ex.exited = true
	ex.timer.Stop()
	s.flushCarry(ex)
	sess := ex.sess
	sess.endTime = nowMS()
	exitCode := float64(-1)
	if signal == "" {
		exitCode = float64(code)
	}
	res := jsonx.NewObject()
	res.Set("success", signal == "" && code == 0)
	res.Set("stdout", string(ex.stdout))
	res.Set("stderr", string(ex.stderr))
	res.Set("exitCode", exitCode)
	res.Set("duration", float64(sess.endTime-sess.startTime))
	switch {
	case sess.status == "timeout":
		res.Set("error", "Execution timed out after "+jsonx.ToString(ex.timeout)+"ms")
		res.Set("success", false)
	case signal != "":
		res.Set("error", "Process terminated by signal: "+signal)
		res.Set("success", false)
		sess.status = "cancelled"
	case code != 0:
		sess.status = "error"
	default:
		sess.status = "completed"
	}
	sess.result = res
	msg := frame("exit", jsonx.MarshalString(res))
	for sub := range ex.subs {
		sub.send(msg)
	}
	s.done[sess.id] = sess
	delete(s.active, sess.id)
	close(ex.done)
	s.mu.Unlock()

	_ = os.RemoveAll(ex.tempDir)
}

// cancel is cancelExecution: false when id is not running here.
func (s *Sandbox) cancel(id string) (found, ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.init()
	ex := s.active[id]
	if ex == nil {
		return s.doneSession(id) != nil, false
	}
	ex.sess.status = "cancelled"
	if !ex.killed {
		s.signal(ex, sigTerm)
	}
	time.AfterFunc(killGrace, func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if !ex.exited {
			s.signal(ex, sigKill)
		}
	})
	return true, true
}

// doneSession is a finished session still kept; s.mu is held.
func (s *Sandbox) doneSession(id string) *session {
	sess := s.done[id]
	if sess != nil && expired(sess) {
		delete(s.done, id)
		return nil
	}
	return sess
}

// session is getSession: a copy, nil when the id is not one of these.
func (s *Sandbox) session(id string) *jsonx.Object {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.init()
	if ex := s.active[id]; ex != nil {
		return ex.sess.obj()
	}
	if sess := s.doneSession(id); sess != nil {
		return sess.obj()
	}
	return nil
}

// Close stops every execution still running (the server is exiting).
func (s *Sandbox) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
	if s.stopSweep != nil {
		close(s.stopSweep)
		s.stopSweep = nil
	}
	for _, ex := range s.active {
		s.signal(ex, sigKill)
	}
}

// outWriter feeds one output pipe: each read is a 'data' chunk, decoded as
// UTF-8 (a character split across reads waits for its tail, where Node's
// per-chunk toString would replace both halves).
type outWriter struct {
	s   *Sandbox
	ex  *execution
	typ string
}

func (w *outWriter) Write(p []byte) (int, error) {
	w.s.mu.Lock()
	defer w.s.mu.Unlock()
	carry := &w.ex.outCarry
	if w.typ == "stderr" {
		carry = &w.ex.errCarry
	}
	buf := append(*carry, p...)
	cut := completePrefix(buf)
	*carry = append([]byte(nil), buf[cut:]...)
	w.s.emit(w.ex, w.typ, buf[:cut])
	return len(p), nil
}

// completePrefix is the length of buf without a trailing lead byte whose
// continuation bytes have not all arrived yet.
func completePrefix(buf []byte) int {
	for back := 1; back <= 3 && back <= len(buf); back++ {
		i := len(buf) - back
		c := buf[i]
		if c&0xC0 == 0x80 {
			continue // a continuation byte: look further back
		}
		need := 0
		switch {
		case c >= 0xC2 && c <= 0xDF:
			need = 2
		case c >= 0xE0 && c <= 0xEF:
			need = 3
		case c >= 0xF0 && c <= 0xF4:
			need = 4
		}
		if need > back {
			return i
		}
		return len(buf)
	}
	return len(buf)
}

// emit appends a decoded chunk and sends it to the subscribers; s.mu is held.
func (s *Sandbox) emit(ex *execution, typ string, b []byte) {
	if len(b) == 0 {
		return
	}
	text := jsonx.DecodeUTF8(b)
	if typ == "stdout" {
		ex.stdout = append(ex.stdout, text...)
	} else {
		ex.stderr = append(ex.stderr, text...)
	}
	msg := frame(typ, text)
	for sub := range ex.subs {
		sub.send(msg)
	}
}

// flushCarry emits what an incomplete sequence left at the end; s.mu is held.
func (s *Sandbox) flushCarry(ex *execution) {
	out, errb := ex.outCarry, ex.errCarry
	ex.outCarry, ex.errCarry = nil, nil
	s.emit(ex, "stdout", out)
	s.emit(ex, "stderr", errb)
}

// frame is JSON.stringify({ type, data }).
func frame(typ, data string) []byte {
	o := jsonx.NewObject()
	o.Set("type", typ)
	o.Set("data", data)
	return jsonx.Marshal(o)
}
