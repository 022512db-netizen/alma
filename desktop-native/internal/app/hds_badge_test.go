package app

import (
	"testing"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// The Dock badge counts each thread that waits on you once, however many
// approvals or questions it holds.
func TestHdsWaitingThreads(t *testing.T) {
	a, _ := liveApp()
	a.msgPend = &msgPendState{
		approvals: []api.ApprovalRequest{{ThreadID: "a"}, {ThreadID: "a"}, {ThreadID: "b"}},
		questions: []api.QuestionRequest{{ThreadID: "b"}, {ThreadID: "c"}},
	}
	if n := hdsWaitingThreads(a); n != 3 {
		t.Fatalf("waiting threads = %d, want 3", n)
	}
}
