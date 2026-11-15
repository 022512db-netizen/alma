//go:build e2e

package app

import (
	"strings"
	"testing"
	"time"
)

// TestE2EUx30Redirect: a message sent while a call waits for approval
// declines the call and goes in; the turn ends instead of hanging on the
// card.
func TestE2EUx30Redirect(t *testing.T) {
	a, p, tt, _ := msgE2EStart(t, msgGapSeed)
	defer a.Close()
	a.msgUI = msgUIState{}
	a.newChat()
	tt.Advance(100 * time.Millisecond)
	a.send("Clean the build output")
	p.until(t, "thread", 10*time.Second, tt, func() bool { return a.current != "" })
	id := a.current
	p.until(t, "approval", 20*time.Second, tt, func() bool { return len(a.ux30Waiting(id)) > 0 })
	tt.Advance(300 * time.Millisecond)
	if a.ux30Placeholder("x", false) == "x" || !tt.HasText("Needs your OK") {
		t.Fatalf("no redirect placeholder: %v", tt.Texts())
	}
	shot(t, tt, "ux30-redirect-hint")
	a.send("Use make clean instead")
	p.until(t, "declined", 20*time.Second, tt, func() bool { return len(a.ux30Waiting(id)) == 0 })
	p.until(t, "turn ends", 30*time.Second, tt, func() bool { return !a.generating[id] })
	ts := a.states[id]
	found := false
	for i := range ts.data.Messages {
		if m := &ts.data.Messages[i]; m.Role() == "user" && strings.Contains(messageText(m), "make clean") {
			found = true
		}
	}
	if !found {
		t.Fatal("the redirect message is not in the thread")
	}
	tt.Advance(500 * time.Millisecond)
	shot(t, tt, "ux30-redirect-done")
}
