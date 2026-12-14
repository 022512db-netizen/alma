//go:build !windows

package mcpclient

import (
	"context"
	"os"
	"os/signal"
	"syscall"
	"testing"
	"time"
)

// A stdio MCP server that signals its own process group (kill -TERM 0) must
// run in an isolated session so it cannot send SIGTERM to alma-server (X: @shenggxhz).
func TestStdioTransportProcessGroupIsolation(t *testing.T) {
	sigCh := make(chan os.Signal, 2)
	signal.Notify(sigCh, syscall.SIGTERM)
	defer signal.Stop(sigCh)

	tr := &stdioTransport{
		command: "sh",
		args:    []string{"-c", "kill -TERM 0"},
		env:     os.Environ(),
	}
	if err := tr.start(context.Background()); err != nil {
		t.Fatalf("start: %v", err)
	}
	defer tr.close()

	select {
	case <-tr.exited:
	case <-time.After(3 * time.Second):
		t.Fatal("child did not exit")
	}

	select {
	case s := <-sigCh:
		t.Fatalf("child kill(0, SIGTERM) leaked signal %v to parent process group", s)
	case <-time.After(150 * time.Millisecond):
	}
}
