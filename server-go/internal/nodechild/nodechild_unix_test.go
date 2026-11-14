//go:build unix

package nodechild

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func init() {
	sessionInfo = func() string {
		sid, _ := unix.Getsid(0)
		return fmt.Sprintf("session leader=%v", sid == os.Getpid())
	}
}

// The child leads a session of its own: as only a process group of its own it
// would be a background job under alma-server's terminal, stopped by the
// kernel (SIGTTOU/SIGTTIN) the first time it touched that terminal.
func TestChildLeadsItsOwnSession(t *testing.T) {
	exe, _ := os.Executable()
	out := &lines{}
	readies := make(chan int, 1)
	s := New(Config{
		Node: exe, Script: "x", Env: append(os.Environ(), "FAKE_NODE=1"),
		Stdout: out, OnReady: func(port int) { readies <- port }, Logf: t.Logf,
	})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- s.Run(ctx) }()
	select {
	case <-readies:
	case <-time.After(10 * time.Second):
		t.Fatal("child never became ready")
	}
	if !strings.Contains(out.String(), "session leader=true") {
		t.Fatalf("child does not lead its own session: %q", out.String())
	}
	cancel()
	<-done
}
