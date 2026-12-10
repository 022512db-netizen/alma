package nodechild

import (
	"context"
	"io"
	"net"
	"os"
	"strings"
	"testing"
	"time"
)

// TestG235Park: a parked child is stopped, the supervisor is idle again
// (no Addr, WaitDemanded blocks), and the next Demand starts a new child.
func TestG235Park(t *testing.T) {
	exe, _ := os.Executable()
	logs := &lines{}
	readies := make(chan int, 4)
	s := New(Config{
		Node: exe, Script: "x", Env: append(os.Environ(), "FAKE_NODE=1"), Stdout: io.Discard, Lazy: true,
		Logf:    func(f string, a ...any) { t.Logf(f, a...); logs.Write([]byte(f + "\n")) },
		OnReady: func(port int) { readies <- port },
	})
	if s.Park("not demanded") {
		t.Fatal("parked a supervisor that was never demanded")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() { s.Run(ctx); close(done) }()

	wctx, c := context.WithTimeout(context.Background(), 20*time.Second)
	defer c()
	if err := s.Need(wctx, "first"); err != nil {
		t.Fatal(err)
	}
	first := <-readies
	addr := s.Addr()
	if addr == "" || s.Idle() {
		t.Fatalf("addr %q idle %v", addr, s.Idle())
	}
	if !s.Park("idle a while") {
		t.Fatal("Park refused")
	}
	if !s.Idle() || s.WakeReason() != "" || s.Parks() != 1 {
		t.Fatalf("after Park: idle %v reason %q parks %d", s.Idle(), s.WakeReason(), s.Parks())
	}
	if s.Park("again") {
		t.Fatal("parked twice")
	}
	// The child goes: its port stops answering and Addr clears.
	deadline := time.Now().Add(15 * time.Second)
	for s.Addr() != "" || s.Ready() {
		if time.Now().After(deadline) {
			t.Fatalf("not parked: addr %q ready %v", s.Addr(), s.Ready())
		}
		time.Sleep(10 * time.Millisecond)
	}
	if c, err := net.DialTimeout("tcp", addr, 200*time.Millisecond); err == nil {
		c.Close()
		t.Fatal("parked child still listening")
	}
	sctx, c2 := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer c2()
	if s.WaitDemanded(sctx) == nil || s.Starts() != 1 {
		t.Fatalf("parked supervisor started again: starts %d", s.Starts())
	}
	if !strings.Contains(logs.String(), "[GoLazy] park %s") || !strings.Contains(logs.String(), "[GoLazy] Node server parked") {
		t.Fatalf("logs: %s", logs)
	}

	// The next Demand wakes a new child.
	if err := s.Need(wctx, "second"); err != nil {
		t.Fatal(err)
	}
	second := <-readies
	if s.Starts() != 2 || s.Idle() || s.WakeReason() != "second" || s.Addr() == "" || second == 0 || first == 0 {
		t.Fatalf("second wake: starts %d idle %v reason %q addr %q", s.Starts(), s.Idle(), s.WakeReason(), s.Addr())
	}
	cancel()
	<-done
	if s.Park("stopping") {
		t.Fatal("parked a stopped supervisor")
	}
}

func TestG235ParkNotLazy(t *testing.T) {
	s := New(Config{Node: "unused", Logf: t.Logf})
	if s.Park("x") || !s.Demanded() || s.Idle() {
		t.Fatal("a supervisor that is not Lazy parked")
	}
}
