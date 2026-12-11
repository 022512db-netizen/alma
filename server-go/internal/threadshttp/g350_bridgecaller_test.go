package threadshttp

import (
	"context"
	"testing"

	"github.com/yetone/alma/server-go/internal/nodebridge"
	"github.com/yetone/alma/server-go/internal/proxy"
)

// G350: a threads-rt wake names the op's own function, not the threadsRT
// wrapper every op goes through. Addr answers "" (no Node is reached).
func TestG350BridgeCaller(t *testing.T) {
	var reasons []string
	b := nodebridge.New(func() string {
		reasons = append(reasons, proxy.BridgeCall())
		return ""
	}, "s")
	s := &Service{Node: b.ThreadsRT}
	g350ActivateLike(s)
	s.NodeLong = nil
	_, _ = s.threadsRTLong(context.Background(), "rollback-files")
	if len(reasons) != 2 {
		t.Fatal(reasons)
	}
	if want := "nodebridge.(*Client).ThreadsRT <- threadshttp.g350ActivateLike"; reasons[0] != want {
		t.Fatalf("%q, want %q", reasons[0], want)
	}
	if want := "nodebridge.(*Client).ThreadsRT <- threadshttp.TestG350BridgeCaller"; reasons[1] != want {
		t.Fatalf("%q, want %q", reasons[1], want)
	}
}

//go:noinline
func g350ActivateLike(s *Service) {
	_, _ = s.threadsRT(context.Background(), "activate", "threadId", "t1")
}
