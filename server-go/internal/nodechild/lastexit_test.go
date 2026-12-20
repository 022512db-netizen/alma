package nodechild

import (
	"context"
	"errors"
	"io"
	"path/filepath"
	"testing"
	"time"
)

// A lazy child that cannot start leaves a Need waiting only as long as its
// caller allows, and LastExit says why (Discord: cgyy).
func TestLastExitWhenNodeCannotStart(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "no-such-node")
	s := New(Config{Node: missing, Script: "x", Stdout: io.Discard, Logf: t.Logf, Lazy: true, MinBackoff: 20 * time.Millisecond, MaxBackoff: 50 * time.Millisecond})
	if s.LastExit() != "" {
		t.Fatalf("LastExit before any start = %q", s.LastExit())
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { s.Run(ctx); close(done) }()
	wctx, c2 := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer c2()
	if err := s.Need(wctx, "tool Task"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Need = %v, want the caller's deadline", err)
	}
	if s.LastExit() == "" || s.Starts() != 0 {
		t.Fatalf("LastExit=%q starts=%d", s.LastExit(), s.Starts())
	}
	cancel()
	<-done
}
