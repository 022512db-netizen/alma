package server

import (
	"testing"

	"github.com/yetone/alma/server-go/internal/nodebridge"
)

// TestG374cMilestoneNoWake: a rearview milestone does not reach Node (its
// notification is a headless no-op); the kill switch calls the bridge.
func TestG374cMilestoneNoWake(t *testing.T) {
	calls := 0
	s := &Server{Bridge: &nodebridge.Client{Addr: func() string { calls++; return "" }}}
	s.rearviewMilestone(100)
	if calls != 0 {
		t.Fatalf("bridge asked %d times", calls)
	}
	t.Setenv("ALMA_NODE_REARVIEW_MILESTONE", "1")
	s.rearviewMilestone(200)
	if calls != 1 {
		t.Fatalf("kill switch: bridge asked %d times", calls)
	}
}
