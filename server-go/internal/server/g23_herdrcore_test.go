package server

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"sync"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/herdr"
)

// TestWatchHerdrCoreStart (herdr P1c): an installed core that is offline at
// boot is started once by Go; from then on Node's environment turns its
// own boot autostart off. A failed start leaves it on.
func TestWatchHerdrCoreStart(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix sockets")
	}
	oldPoll, oldIdle, oldStart := herdrPoll, herdrIdlePoll, herdrStartCore
	herdrPoll, herdrIdlePoll = 20*time.Millisecond, 50*time.Millisecond
	t.Cleanup(func() { herdrPoll, herdrIdlePoll, herdrStartCore = oldPoll, oldIdle, oldStart })
	home, err := os.MkdirTemp("/tmp", "g23c")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(home) })
	bin := filepath.Join(home, ".local", "bin", "herdr-core")
	if err := os.MkdirAll(filepath.Dir(bin), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bin, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var started []string
	fail := error(nil)
	herdrStartCore = func(_ context.Context, b string, env []string, goos string, _ herdr.Run) error {
		mu.Lock()
		defer mu.Unlock()
		started = append(started, b)
		return fail
	}
	count := func() int { mu.Lock(); defer mu.Unlock(); return len(started) }
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Started once, Node told not to start it again; herdr coming up wakes Node.
	s, wakes := watchServer(t, home)
	if got := s.herdrNodeEnv(); got != nil {
		t.Fatalf("before the start: %v", got)
	}
	done := make(chan struct{})
	go func() { s.watchHerdr(ctx); close(done) }()
	time.Sleep(300 * time.Millisecond)
	if n := count(); n != 1 || started[0] != bin {
		t.Fatalf("starts %v, want one of %s", started, bin)
	}
	if got := s.herdrNodeEnv(); !reflect.DeepEqual(got, []string{"ALMA_HERDR_AUTOSTART=0"}) {
		t.Fatalf("Node's env after Go's start: %v", got)
	}
	if w := wakes(); len(w) != 0 {
		t.Fatalf("woke %v before herdr answered", w)
	}
	listenHerdr(t, filepath.Join(home, ".config", "herdr", "herdr.sock"))
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("watcher still running")
	}
	if w := wakes(); !reflect.DeepEqual(w, []string{"herdr online"}) || count() != 1 {
		t.Fatalf("wakes %v, starts %d", w, count())
	}

	// A failed start: Node keeps its autostart.
	os.Remove(filepath.Join(home, ".config", "herdr", "herdr.sock"))
	mu.Lock()
	started, fail = nil, errors.New("no")
	mu.Unlock()
	s, _ = watchServer(t, home)
	ctx2, cancel2 := context.WithCancel(ctx)
	done2 := make(chan struct{})
	go func() { s.watchHerdr(ctx2); close(done2) }()
	time.Sleep(300 * time.Millisecond)
	cancel2()
	<-done2 // ended before the next case swaps the globals
	if count() != 1 || s.herdrNodeEnv() != nil {
		t.Fatalf("failed start: starts %d, env %v", count(), s.herdrNodeEnv())
	}

	// ALMA_HERDR_AUTOSTART=0, ALMA_HERDR_SESSION, and the kill switch: no start.
	for _, c := range []struct{ env, kill string }{{"ALMA_HERDR_AUTOSTART=0", ""}, {"ALMA_HERDR_SESSION=x", ""}, {"", herdrCoreKill}} {
		mu.Lock()
		started, fail = nil, nil
		mu.Unlock()
		s, _ = watchServer(t, home)
		if c.env != "" {
			s.nodeEnv = append(s.nodeEnv, c.env)
		}
		if c.kill != "" {
			t.Setenv(c.kill, "1")
		}
		ctx3, cancel3 := context.WithCancel(ctx)
		done3 := make(chan struct{})
		go func() { s.watchHerdr(ctx3); close(done3) }()
		time.Sleep(200 * time.Millisecond)
		cancel3()
		<-done3 // ended before the next case swaps the globals
		if count() != 0 {
			t.Fatalf("%+v: started %v", c, started)
		}
	}
	t.Setenv(herdrCoreKill, "")

	// Windows, until its pipe probe has passed a real run: Go neither
	// starts the core nor watches herdr (the boot wakes Node, as before
	// P1b), even with herdr answering.
	herdrGOOS = "windows"
	t.Cleanup(func() { herdrGOOS = runtime.GOOS })
	listenHerdr(t, filepath.Join(home, ".config", "herdr", "herdr.sock"))
	mu.Lock()
	started, fail = nil, nil
	mu.Unlock()
	s, wakes = watchServer(t, home)
	done = make(chan struct{})
	go func() { s.watchHerdr(ctx); close(done) }()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("Windows: the watcher ran")
	}
	if w := wakes(); count() != 0 || len(w) != 0 || s.herdrNodeEnv() != nil {
		t.Fatalf("Windows: starts %d, wakes %v, env %v", count(), w, s.herdrNodeEnv())
	}
}
