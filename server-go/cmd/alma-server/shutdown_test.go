//go:build !windows

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// fakeNodeScript is the "server.mjs" the server under test hands its Node
// child: the child is this test binary again, which sees the name as its
// first argument.
const fakeNodeScript = "alma-shutdown-fake-node.mjs"

// The test binary doubles as the server (ALMA_SHUTDOWN_TEST=server runs
// main) and as the Node child that server starts.
func TestMain(m *testing.M) {
	if len(os.Args) > 1 && filepath.Base(os.Args[1]) == fakeNodeScript {
		fakeNode()
		os.Exit(0)
	}
	if os.Getenv("ALMA_SHUTDOWN_TEST") == "server" {
		main()
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// fakeNode is a Node server that answers /api/health, takes the Go hubs'
// WebSocket upstreams, writes its pid next to the script, and goes, as Node
// does, on SIGTERM or when the watchdog's stdin closes.
func fakeNode() {
	l, err := net.Listen("tcp", "127.0.0.1:"+os.Getenv("ALMA_LISTEN_PORT"))
	if err != nil {
		os.Exit(3)
	}
	_ = os.WriteFile(os.Args[1]+".pid", []byte(strconv.Itoa(os.Getpid())), 0o644)
	go func() {
		_, _ = io.Copy(io.Discard, os.Stdin)
		os.Exit(0)
	}()
	_ = http.Serve(l, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/health" {
			io.WriteString(w, `{"status":"ok"}`)
			return
		}
		c, err := websocket.Accept(w, r, nil) // the Go hubs' upstreams stay open
		if err != nil {
			return
		}
		for {
			_, b, err := c.Read(context.Background())
			if err != nil {
				return
			}
			// The /ws/threads bridge (internal/threads/ws.go): a client's open
			// gets its first frame, a fence its echo.
			var env struct{ Type, Op, ClientID, ID string }
			if json.Unmarshal(b, &env) != nil || env.Type != "__alma_go" {
				continue
			}
			switch env.Op {
			case "open":
				id, _ := json.Marshal(env.ClientID) // the frame starts with "type", as Go reads it
				out := `{"type":"__alma_go","op":"send","clientId":` + string(id) + `,"payload":"{\"type\":\"connected\"}"}`
				_ = c.Write(context.Background(), websocket.MessageText, []byte(out))
			case "fence":
				_ = c.Write(context.Background(), websocket.MessageText, b)
			}
		}
	}))
}

type syncBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuf) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuf) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// exitBound is how soon the server must be gone after SIGTERM: Node's
// headless entry exits within 4 s (server-entry.ts), and the desktop app
// SIGKILLs its sidecar 5 s after asking (desktop-native fa6Stop), which
// would skip the database close.
const exitBound = 4 * time.Second

// TestSigtermExitsPromptly: a server with Node woken and a /ws/threads
// client open exits within exitBound of SIGTERM, Node child included.
func TestSigtermExitsPromptly(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for _, d := range []string{"data", "run"} {
		if err := os.MkdirAll(filepath.Join(dir, d), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	fixture, err := filepath.Abs(filepath.Join("..", "..", "contract", "testdata", "models-dev.json"))
	if err != nil {
		t.Fatal(err)
	}
	port := freePort(t)
	script := filepath.Join(dir, fakeNodeScript)
	var env []string
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		switch k {
		case "XDG_STATE_HOME", "XDG_CONFIG_HOME", "HERDR_SESSION", "HERDR_SOCKET_PATH", "HERDR_SOCKET", "HC_SESSION", "HC_SOCKET",
			"ALMA_SAFE_STORAGE_KEY", "ALMA_SAFE_STORAGE_ELECTRON_KEY", "ALMA_SAFE_STORAGE_ELECTRON_CBC_KEY", "ALMA_GO_ROUTES", "ALMA_NODE_PORT":
			continue
		}
		env = append(env, kv)
	}
	// The same stand-ins the contract suite uses: nothing reaches models.dev,
	// the plugin registry, the auth server or a herdr of this machine.
	env = append(env,
		"ALMA_SHUTDOWN_TEST=server",
		"HOME="+dir,
		"SHELL=/bin/sh",
		"ALMA_DATA_DIR="+filepath.Join(dir, "data"),
		"ALMA_PORT="+strconv.Itoa(port),
		"ALMA_NODE_BIN="+exe,
		"ALMA_NODE_SERVER="+script,
		"ALMA_GO_LAZY_NODE=0", // Node starts with the server
		"ALMA_TEST_MODELS_DEV="+fixture,
		"ALMA_TEST_PLUGIN_REGISTRY_URL=http://127.0.0.1:9/registry.json",
		"ALMA_TEST_AUTH_BASE=http://127.0.0.1:9",
		"ALMA_TEST_BUN_PATH="+filepath.Join(dir, "bun", "bun"),
		"ALMA_TEST_COMPUTER_USE_HELPER="+filepath.Join(dir, "cu", "none"),
		"XDG_RUNTIME_DIR="+filepath.Join(dir, "run"),
	)
	cmd := exec.Command(exe)
	cmd.Env = env
	out := &syncBuf{}
	cmd.Stdout, cmd.Stderr = out, out
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()
	defer func() {
		select {
		case <-exited:
		default:
			_ = cmd.Process.Kill()
			<-exited
		}
		if t.Failed() {
			t.Logf("server output:\n%s", out.String())
		}
	}()

	base := "http://127.0.0.1:" + strconv.Itoa(port)
	waitFor(t, 30*time.Second, "the server's health", exited, func() bool {
		resp, err := http.Get(base + "/api/health")
		if err != nil {
			return false
		}
		resp.Body.Close()
		return resp.StatusCode == 200
	})
	var nodePid int
	waitFor(t, 30*time.Second, "the Node child", exited, func() bool {
		b, err := os.ReadFile(script + ".pid")
		if err != nil {
			return false
		}
		nodePid, _ = strconv.Atoi(string(b))
		return nodePid > 0 && strings.Contains(out.String(), "Node server started")
	})

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	c, _, err := websocket.Dial(ctx, "ws://127.0.0.1:"+strconv.Itoa(port)+"/ws/threads", nil)
	if err != nil {
		t.Fatalf("dial /ws/threads: %v", err)
	}
	defer c.CloseNow()
	go func() { // the client reads until the server goes
		for {
			if _, _, err := c.Read(context.Background()); err != nil {
				return
			}
		}
	}()

	start := time.Now()
	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-exited:
		took := time.Since(start)
		exited <- err // for the deferred check
		if err != nil {
			t.Fatalf("exit after SIGTERM: %v", err)
		}
		if took > exitBound {
			t.Fatalf("exited %v after SIGTERM, want under %v", took.Round(time.Millisecond), exitBound)
		}
		t.Logf("exited %v after SIGTERM", took.Round(time.Millisecond))
	case <-time.After(20 * time.Second):
		t.Fatalf("still running 20 s after SIGTERM (want under %v)", exitBound)
	}
	if !strings.Contains(out.String(), "Shutting down") {
		t.Fatal("no shutdown line")
	}
	waitFor(t, 2*time.Second, "the Node child's exit", nil, func() bool {
		return errors.Is(syscall.Kill(nodePid, 0), syscall.ESRCH)
	})
}

func freePort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

// waitFor polls cond until it holds; a server that exits meanwhile fails it.
func waitFor(t *testing.T, d time.Duration, what string, exited chan error, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(d)
	for !cond() {
		if exited != nil {
			select {
			case err := <-exited:
				exited <- err
				t.Fatalf("the server exited (%v) waiting for %s", err, what)
			default:
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out after %v waiting for %s", d, what)
		}
		time.Sleep(20 * time.Millisecond)
	}
}
