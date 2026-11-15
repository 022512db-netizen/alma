package app

import (
	"testing"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// TestUx30Redirect: while a call of the open thread waits, the composer
// says typing redirects; another thread's approval leaves it alone.
func TestUx30Redirect(t *testing.T) {
	a, _ := liveApp()
	a.current = "t1"
	s := a.msgPending()
	ph := "Type a message..."
	if got := a.ux30Placeholder(ph, false); got != ph {
		t.Fatalf("idle %q", got)
	}
	s.approvals = []api.ApprovalRequest{{RequestID: "r1", ThreadID: "t2"}}
	if got := a.ux30Placeholder(ph, false); got != ph {
		t.Fatalf("other thread %q", got)
	}
	s.approvals = append(s.approvals, api.ApprovalRequest{RequestID: "r2", ThreadID: "t1"})
	if got := a.ux30Placeholder(ph, false); got == ph {
		t.Fatal("no redirect hint")
	}
	if w := a.ux30Waiting("t1"); len(w) != 1 || w[0].RequestID != "r2" {
		t.Fatalf("waiting %+v", w)
	}
	if got := a.ux30Placeholder(ph, true); got != ph {
		t.Fatalf("home %q", got)
	}
}
