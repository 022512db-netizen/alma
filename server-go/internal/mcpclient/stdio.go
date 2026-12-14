package mcpclient

import (
	"bufio"
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// defaultInheritedEnv is DEFAULT_INHERITED_ENV_VARS.
func defaultInheritedEnv() []string {
	if runtime.GOOS == "windows" {
		return []string{"APPDATA", "HOMEDRIVE", "HOMEPATH", "LOCALAPPDATA", "PATH", "PROCESSOR_ARCHITECTURE", "SYSTEMDRIVE", "SYSTEMROOT", "TEMP", "USERNAME", "USERPROFILE", "PROGRAMFILES"}
	}
	return []string{"HOME", "LOGNAME", "PATH", "SHELL", "TERM", "USER"}
}

// defaultStdioNoProxy keeps local and private LAN addresses direct when
// Settings → Network's proxy is passed into a stdio MCP server.
const defaultStdioNoProxy = "localhost,127.0.0.1,::1,10.0.0.0/8,172.16.0.0/12,192.168.0.0/16,169.254.0.0/16,fc00::/7,fe80::/10,.local,.internal"

// stdioEnv is { ...getDefaultEnvironment(), ...proxy, ...config.env } as an
// ordered list of pairs (a later key replaces an earlier one). proxy is
// Settings → Network's (ChildProxyURL, "" for none), so npx, uvx and the
// server itself go through it, local and private LAN addresses aside
// (Discord: xinmm, yuancjun). The server's own env still wins.
func stdioEnv(extra *jsonx.Object, proxy, noProxy string) []string {
	type kv struct{ k, v string }
	var list []kv
	set := func(k, v string) {
		for i := range list {
			if envKeyEqual(list[i].k, k) {
				list[i].v = v
				return
			}
		}
		list = append(list, kv{k, v})
	}
	for _, k := range defaultInheritedEnv() {
		v, ok := os.LookupEnv(k)
		if !ok || strings.HasPrefix(v, "()") {
			continue
		}
		set(k, v)
	}
	if proxy != "" {
		for _, k := range []string{"HTTP_PROXY", "HTTPS_PROXY", "http_proxy", "https_proxy"} {
			set(k, proxy)
		}
		if strings.HasPrefix(proxy, "socks") {
			set("ALL_PROXY", proxy)
			set("all_proxy", proxy)
		}
		if strings.TrimSpace(noProxy) == "" {
			noProxy = defaultStdioNoProxy
		}
		set("NO_PROXY", noProxy)
		set("no_proxy", noProxy)
	}
	if extra != nil {
		for _, k := range extra.Keys() {
			v := extra.Val(k)
			if v == nil {
				continue // undefined/null env values are dropped by spawn
			}
			set(k, jsonx.ToString(v))
		}
	}
	out := make([]string, len(list))
	for i, e := range list {
		out[i] = e.k + "=" + e.v
	}
	return out
}

func envKeyEqual(a, b string) bool {
	if runtime.GOOS == "windows" {
		return strings.EqualFold(a, b)
	}
	return a == b
}

func envLookup(env []string, key string) string {
	for i := len(env) - 1; i >= 0; i-- {
		k, v, _ := strings.Cut(env[i], "=")
		if envKeyEqual(k, key) {
			return v
		}
	}
	return ""
}

// spawnError is Node's spawn error: "spawn <cmd> <CODE>".
func spawnError(command string, err error) error {
	code := "ENOENT"
	switch {
	case errors.Is(err, fs.ErrPermission):
		code = "EACCES"
	case errors.Is(err, exec.ErrNotFound), errors.Is(err, fs.ErrNotExist):
		code = "ENOENT"
	default:
		var errno syscall.Errno
		if errors.As(err, &errno) {
			if s := errnoName(errno); s != "" {
				code = s
			}
		}
	}
	return errors.New("spawn " + command + " " + code)
}

func errnoName(e syscall.Errno) string {
	switch e {
	case syscall.ENOENT:
		return "ENOENT"
	case syscall.EACCES:
		return "EACCES"
	case syscall.ENOTDIR:
		return "ENOTDIR"
	}
	return ""
}

// lookCommand resolves command as libuv does on POSIX (execvp with the
// child's PATH); on Windows it is cross-spawn's PATH+PATHEXT search.
func lookCommand(command string, env []string) (string, error) {
	if runtime.GOOS == "windows" {
		return exec.LookPath(command)
	}
	if strings.Contains(command, "/") {
		return command, nil
	}
	if command == "" {
		return "", exec.ErrNotFound
	}
	path := envLookup(env, "PATH")
	if path == "" {
		path = "/usr/bin:/bin" // execvp's default
	}
	denied := false
	for _, dir := range filepath.SplitList(path) {
		if dir == "" {
			dir = "."
		}
		p := filepath.Join(dir, command)
		st, err := os.Stat(p)
		if err != nil || st.IsDir() {
			continue
		}
		if st.Mode()&0o111 == 0 {
			denied = true
			continue
		}
		return p, nil
	}
	if denied {
		return "", fs.ErrPermission
	}
	return "", exec.ErrNotFound
}

// stdioTransport is StdioClientTransport: newline-delimited JSON-RPC on a
// child's stdin/stdout; stderr goes to onStderr in chunks.
type stdioTransport struct {
	command  string
	args     []string
	env      []string
	cwd      string // the child's working directory ("": Alma's)
	h        handlers
	onStderr func(chunk string)

	mu     sync.Mutex
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	exited chan struct{}
}

func (t *stdioTransport) setProtocolVersion(string) {}

func (t *stdioTransport) start(ctx context.Context) error {
	path, err := lookCommand(t.command, t.env)
	if err != nil {
		return spawnError(t.command, err)
	}
	cmd := exec.Command(path, t.args...)
	cmd.Args[0] = t.command
	cmd.Env = t.env
	cmd.Dir = t.cwd
	hideWindow(cmd)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return spawnError(t.command, err)
	}
	t.mu.Lock()
	t.cmd, t.stdin, t.exited = cmd, stdin, make(chan struct{})
	exited := t.exited
	t.mu.Unlock()

	var readers sync.WaitGroup
	readers.Add(2)
	go func() {
		defer readers.Done()
		buf := make([]byte, 32*1024)
		for {
			n, err := stderr.Read(buf)
			if n > 0 && t.onStderr != nil {
				t.onStderr(string(buf[:n]))
			}
			if err != nil {
				return
			}
		}
	}()
	go func() {
		defer readers.Done()
		br := bufio.NewReaderSize(stdout, 64*1024)
		for {
			line, err := br.ReadBytes('\n')
			if len(line) > 0 && (err == nil) {
				t.deliver(line)
			}
			if err != nil {
				return
			}
		}
	}()
	go func() {
		readers.Wait()
		_ = cmd.Wait()
		close(exited)
		if t.h.onClose != nil {
			t.h.onClose()
		}
	}()
	return nil
}

func (t *stdioTransport) deliver(line []byte) {
	line = []byte(strings.TrimSuffix(strings.TrimSuffix(string(line), "\n"), "\r"))
	v, err := jsonx.Parse(line)
	if err != nil {
		return // the SDK reports it through onerror and drops the line
	}
	msg, ok := jsonx.AsObject(v)
	if !ok || msg.Val("jsonrpc") != "2.0" {
		return
	}
	if t.h.onMessage != nil {
		t.h.onMessage(msg)
	}
}

func (t *stdioTransport) send(_ context.Context, msg *jsonx.Object) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.stdin == nil {
		return errors.New("Not connected")
	}
	b := append(jsonx.Marshal(msg), '\n')
	_, err := t.stdin.Write(b)
	return err
}

// close ends stdin, then SIGTERM after 2s, then SIGKILL after 2s more.
func (t *stdioTransport) close() {
	t.mu.Lock()
	cmd, stdin, exited := t.cmd, t.stdin, t.exited
	t.cmd, t.stdin = nil, nil
	t.mu.Unlock()
	if cmd == nil {
		return
	}
	_ = stdin.Close()
	select {
	case <-exited:
		return
	case <-time.After(2 * time.Second):
	}
	terminate(cmd.Process)
	select {
	case <-exited:
		return
	case <-time.After(2 * time.Second):
	}
	_ = cmd.Process.Kill()
}
