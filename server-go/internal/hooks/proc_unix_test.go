//go:build !windows

package hooks

import (
	"context"
	"os"
	"os/signal"
	"syscall"
	"testing"
	"time"
)

// A user hook running `kill -TERM 0` runs in its own session and cannot send
// SIGTERM to alma-server (X: @shenggxhz).
func TestHookCommandProcessGroupIsolation(t *testing.T) {
	sigCh := make(chan os.Signal, 2)
	signal.Notify(sigCh, syscall.SIGTERM)
	defer signal.Stop(sigCh)

	res := execCommand(context.Background(), Command{Command: "kill -TERM 0", Timeout: 2 * time.Second}, nil, os.Environ(), func(string, ...any) {})
	if res.exitCode == 0 {
		t.Fatalf("expected non-zero exit code for self-signalling hook")
	}
	select {
	case s := <-sigCh:
		t.Fatalf("hook kill(0, SIGTERM) leaked signal %v to parent process group", s)
	case <-time.After(150 * time.Millisecond):
	}
}
