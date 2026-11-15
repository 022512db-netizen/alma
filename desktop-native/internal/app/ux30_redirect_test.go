package app

import (
	"testing"
	"time"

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

// TestUx30TypingGuard: an approval that shows up mid-sentence is held, so
// the Enter that ends the sentence does not decline it; once the user
// pauses, a send redirects again. One seen before typing is never held.
func TestUx30TypingGuard(t *testing.T) {
	now := time.Unix(1000, 0)
	old := ux30Now
	ux30Now = func() time.Time { return now }
	t.Cleanup(func() { ux30Now = old })
	a, _ := liveApp()
	a.current = "t1"
	s := a.msgPending()
	s.approvals = []api.ApprovalRequest{{RequestID: "seen", ThreadID: "t1"}}
	a.ux30Track("t1", "", true)
	a.ux30Track("t1", "no, use", true) // typing
	if a.ux30Held("seen") {
		t.Fatal("an approval on screen before typing is held")
	}
	now = now.Add(300 * time.Millisecond)
	s.approvals = append(s.approvals, api.ApprovalRequest{RequestID: "new", ThreadID: "t1"})
	a.ux30Track("t1", "no, use make", true)
	if !a.ux30Held("new") {
		t.Fatal("an approval arriving mid-sentence is not held")
	}
	now = now.Add(2 * time.Second) // a pause
	if a.ux30Held("new") {
		t.Fatal("still held after a pause")
	}
	a.ux30Track("t1", "no, use make", true)
	if a.ux30G.held != nil {
		t.Fatal("the pause did not release it")
	}
}
