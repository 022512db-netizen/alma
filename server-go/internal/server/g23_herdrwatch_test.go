package server

import (
	"bufio"
	"context"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/nodechild"
)

// watchServer is a lazy server whose Node is idle; wakes collects the
// "[GoLazy] wake" reasons.
func watchServer(t *testing.T, home string) (*Server, func() []string) {
	t.Helper()
	var mu sync.Mutex
	var wakes []string
	child := nodechild.New(nodechild.Config{Lazy: true, Logf: func(f string, a ...any) {
		if f == "[GoLazy] wake %s" {
			mu.Lock()
			wakes = append(wakes, a[0].(string))
			mu.Unlock()
		}
	}})
	s := &Server{Child: child, nodeEnv: []string{"HOME=" + home, "SHELL=/usr/bin/true", "PATH=" + filepath.Join(home, "nobin")}}
	return s, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), wakes...)
	}
}

// listenHerdr is an old herdr answering session.snapshot.
func listenHerdr(t *testing.T, sock string) {
	t.Helper()
	_ = os.MkdirAll(filepath.Dir(sock), 0o700)
	l, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				if line, err := bufio.NewReader(c).ReadString('\n'); err == nil && strings.Contains(line, "session.snapshot") {
					c.Write([]byte(`{"id":"alma:1","result":{"snapshot":{"workspaces":[]}}}` + "\n"))
				}
			}()
		}
	}()
}

func TestWatchHerdr(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix sockets")
	}
	oldPoll, oldIdle := herdrPoll, herdrIdlePoll
	herdrPoll, herdrIdlePoll = 20*time.Millisecond, 50*time.Millisecond
	t.Cleanup(func() { herdrPoll, herdrIdlePoll = oldPoll, oldIdle })
	home, err := os.MkdirTemp("/tmp", "g23w")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(home) })
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// herdr starts after the boot: the watcher wakes Node once.
	s, wakes := watchServer(t, home)
	done := make(chan struct{})
	go func() { s.watchHerdr(ctx); close(done) }()
	time.Sleep(200 * time.Millisecond)
	if w := wakes(); len(w) != 0 {
		t.Fatalf("woken with herdr down: %v", w)
	}
	listenHerdr(t, filepath.Join(home, ".config", "herdr", "herdr.sock"))
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the watcher did not see herdr come up")
	}
	if w := wakes(); len(w) != 1 || w[0] != "herdr online" {
		t.Fatalf("wakes %v", w)
	}

	// Node woken for something else: the watcher hands herdr to it and
	// stops, though herdr answers (one reader at a time).
	s, wakes = watchServer(t, home)
	s.need("something else")
	done = make(chan struct{})
	go func() { s.watchHerdr(ctx); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the watcher kept going with Node up")
	}
	if w := wakes(); len(w) != 1 || w[0] != "something else" {
		t.Fatalf("wakes %v", w)
	}

	// Windows, until its pipe probe has passed a real run: no watching
	// (the boot wakes Node instead, as before P1b).
	herdrGOOS = "windows"
	t.Cleanup(func() { herdrGOOS = runtime.GOOS })
	s, wakes = watchServer(t, home)
	done = make(chan struct{})
	go func() { s.watchHerdr(ctx); close(done) }()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("Windows: the watcher ran")
	}
	if w := wakes(); len(w) != 0 {
		t.Fatalf("Windows woke %v", w)
	}
	herdrGOOS = runtime.GOOS

	// The kill switch: no watching.
	t.Setenv(herdrBootKill, "1")
	s, wakes = watchServer(t, home)
	s.watchHerdr(ctx)
	if w := wakes(); len(w) != 0 {
		t.Fatalf("kill switch woke %v", w)
	}
}
