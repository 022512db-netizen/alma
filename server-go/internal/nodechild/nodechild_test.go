package nodechild

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

// The test binary doubles as the "node" the supervisor runs: with
// FAKE_NODE=1 it serves /api/health on ALMA_LISTEN_PORT, exits on
// /crash, and (like the watchdog) when its stdin closes.
func TestMain(m *testing.M) {
	if os.Getenv("FAKE_NODE") == "1" {
		fakeNode()
		return
	}
	os.Exit(m.Run())
}

func fakeNode() {
	l, err := net.Listen("tcp", "127.0.0.1:"+os.Getenv("ALMA_LISTEN_PORT"))
	if err != nil {
		os.Exit(3)
	}
	fmt.Println("fake node up", os.Args[1:], "watchdog="+os.Getenv("ALMA_STDIN_WATCHDOG"))
	if sessionInfo != nil {
		fmt.Println(sessionInfo())
	}
	if v := os.Getenv("ALMA_TEST_MORE"); v != "" {
		fmt.Println("more=" + v)
	}
	go func() {
		_, _ = io.Copy(io.Discard, os.Stdin)
		os.Exit(0)
	}()
	mux := http.NewServeMux()
	mux.HandleFunc("/api/health", func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, `{"status":"ok"}`) })
	mux.HandleFunc("/crash", func(w http.ResponseWriter, r *http.Request) { os.Exit(7) })
	mux.HandleFunc("/relaunch", func(w http.ResponseWriter, r *http.Request) { os.Exit(RelaunchExitCode) })
	_ = http.Serve(l, mux)
}

// sessionInfo, set on unix, describes the fake node's session.
var sessionInfo func() string

type lines struct {
	mu sync.Mutex
	b  strings.Builder
}

func (l *lines) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}
func (l *lines) String() string { l.mu.Lock(); defer l.mu.Unlock(); return l.b.String() }

func TestRestartAfterCrash(t *testing.T) {
	exe, _ := os.Executable()
	out := &lines{}
	readies := make(chan int, 10)
	s := New(Config{
		Node: exe, Script: "server.mjs", Args: []string{"serve"},
		Env:        append(os.Environ(), "FAKE_NODE=1"),
		Stdout:     out,
		MinBackoff: 20 * time.Millisecond,
		OnReady:    func(port int) { readies <- port },
		Logf:       t.Logf,
	})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- s.Run(ctx) }()

	wait := func() int {
		select {
		case p := <-readies:
			return p
		case <-time.After(10 * time.Second):
			t.Fatal("child never became ready")
			return 0
		}
	}
	p1 := wait()
	if !s.Ready() || s.Addr() != fmt.Sprintf("127.0.0.1:%d", p1) {
		t.Fatalf("ready=%v addr=%q", s.Ready(), s.Addr())
	}
	// Just the script and its arguments: no inline --import=data: script on
	// the command line (antivirus heuristics flag it); the stdin watchdog is
	// asked for through the env instead.
	if !strings.Contains(out.String(), "fake node up [server.mjs serve] watchdog=1") {
		t.Fatalf("child output not forwarded, args or watchdog env wrong: %q", out.String())
	}

	_, _ = http.Get("http://" + s.Addr() + "/crash")
	p2 := wait()
	if s.Starts() != 2 {
		t.Fatalf("starts = %d", s.Starts())
	}
	resp, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d/api/health", p2))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()

	cancel()
	select {
	case <-done:
	case <-time.After(15 * time.Second):
		t.Fatal("Run did not return after cancel")
	}
	if s.Ready() {
		t.Fatal("still ready after stop")
	}
	if _, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", p2), time.Second); err == nil {
		t.Fatal("the child outlived the supervisor")
	}
}

// A child that exits with RelaunchExitCode (the self-updater has a new
// version in place) is not restarted: Run returns ErrRelaunch, for the Go
// server to exit with that code and the package's launcher to start the
// newest version.
func TestRelaunchExitIsHandedUp(t *testing.T) {
	exe, _ := os.Executable()
	readies := make(chan int, 4)
	s := New(Config{
		Node: exe, Script: "x", Env: append(os.Environ(), "FAKE_NODE=1"), Stdout: io.Discard,
		MinBackoff: 20 * time.Millisecond, OnReady: func(port int) { readies <- port }, Logf: t.Logf,
	})
	done := make(chan error, 1)
	go func() { done <- s.Run(context.Background()) }()
	select {
	case <-readies:
	case <-time.After(10 * time.Second):
		t.Fatal("child never became ready")
	}
	_, _ = http.Get("http://" + s.Addr() + "/relaunch")
	select {
	case err := <-done:
		if err != ErrRelaunch {
			t.Fatalf("Run = %v, want ErrRelaunch", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Run did not return after the relaunch exit")
	}
	if s.Starts() != 1 {
		t.Fatalf("starts = %d, want 1 (no restart of the old version)", s.Starts())
	}
}

// WaitReady blocks across a restart and returns once the new child is up.
func TestWaitReadyBlocksUntilHealthy(t *testing.T) {
	exe, _ := os.Executable()
	s := New(Config{Node: exe, Script: "x", Env: append(os.Environ(), "FAKE_NODE=1"), Stdout: io.Discard, Logf: t.Logf})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	short, c2 := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer c2()
	if err := s.WaitReady(short); err == nil {
		t.Fatal("ready before start")
	}
	go s.Run(ctx)
	wctx, c3 := context.WithTimeout(context.Background(), 10*time.Second)
	defer c3()
	if err := s.WaitReady(wctx); err != nil {
		t.Fatal(err)
	}
}

// G19: a Lazy supervisor starts nothing until Demand, and Need starts the
// child and waits for it; only the first Demand's reason is kept.
func TestLazyStartsOnDemand(t *testing.T) {
	exe, _ := os.Executable()
	s := New(Config{Node: exe, Script: "x", Env: append(os.Environ(), "FAKE_NODE=1"), Stdout: io.Discard, Logf: t.Logf, Lazy: true})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() { s.Run(ctx); close(done) }()
	time.Sleep(200 * time.Millisecond)
	if s.Starts() != 0 || !s.Idle() || s.Addr() != "" {
		t.Fatalf("lazy child started: starts=%d idle=%v addr=%q", s.Starts(), s.Idle(), s.Addr())
	}
	wctx, c3 := context.WithTimeout(context.Background(), 10*time.Second)
	defer c3()
	if err := s.Need(wctx, "first"); err != nil {
		t.Fatal(err)
	}
	s.Demand("second")
	if s.Starts() != 1 || s.Idle() || s.WakeReason() != "first" {
		t.Fatalf("starts=%d idle=%v reason=%q", s.Starts(), s.Idle(), s.WakeReason())
	}
	cancel()
	<-done
}

// MoreEnv (herdr P1c) is read at each start: what it says when Node wakes
// is in the child's environment.
func TestMoreEnv(t *testing.T) {
	exe, _ := os.Executable()
	var out lines
	more := []string(nil)
	s := New(Config{Node: exe, Script: "x", Env: append(os.Environ(), "FAKE_NODE=1"), Stdout: &out, Logf: t.Logf, Lazy: true,
		MoreEnv: func() []string { return more }})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() { s.Run(ctx); close(done) }()
	more = []string{"ALMA_TEST_MORE=yes"} // after New, before the wake
	wctx, c3 := context.WithTimeout(context.Background(), 10*time.Second)
	defer c3()
	if err := s.Need(wctx, "first"); err != nil {
		t.Fatal(err)
	}
	if err := s.WaitReady(wctx); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 50 && !strings.Contains(out.String(), "more=yes"); i++ {
		time.Sleep(20 * time.Millisecond)
	}
	if !strings.Contains(out.String(), "more=yes") {
		t.Fatalf("child output %q", out.String())
	}
	cancel()
	<-done
}

// A lazy supervisor that is never asked for returns from Run on shutdown.
func TestLazyNeverDemandedStops(t *testing.T) {
	s := New(Config{Node: "/nonexistent", Lazy: true, Logf: t.Logf})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { s.Run(ctx); close(done) }()
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not return")
	}
	if s.Starts() != 0 {
		t.Fatal("started")
	}
	// Not lazy: demanded from the start.
	if !New(Config{}).Demanded() {
		t.Fatal("eager supervisor not demanded")
	}
}

// Once Run's ctx ends, a caller waiting for a child that will not come
// (a bridge call made while the server stops) is answered at once.
func TestWaitReadyEndsOnStop(t *testing.T) {
	s := New(Config{Node: "/nonexistent", Script: "x", Stdout: io.Discard, Stderr: io.Discard, Logf: t.Logf, MinBackoff: time.Hour})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { s.Run(ctx); close(done) }()
	waited := make(chan error, 1)
	go func() {
		wctx, c := context.WithTimeout(context.Background(), 30*time.Second)
		defer c()
		waited <- s.WaitReady(wctx)
	}()
	time.Sleep(100 * time.Millisecond)
	cancel()
	select {
	case err := <-waited:
		if err != ErrStopped {
			t.Fatalf("WaitReady = %v, want ErrStopped", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("WaitReady still waiting after the stop")
	}
	<-done
	// Later callers are answered at once too.
	if err := s.WaitReady(context.Background()); err != ErrStopped {
		t.Fatalf("WaitReady after stop = %v", err)
	}
}
