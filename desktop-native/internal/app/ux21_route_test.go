package app

import "testing"

// A reference's /chat/<thread>#msg-<message> route opens the thread and
// scrolls to the message, not a thread named with the anchor.
func TestUx21RouteAnchor(t *testing.T) {
	a, _ := liveApp()
	id := a.threads[0].ID
	if !a.c2OpenRoute("/chat/" + id + "#msg-m9") {
		t.Fatal("route not taken")
	}
	if a.current != id {
		t.Fatalf("current %q, want %q", a.current, id)
	}
	if j := a.srcS().jump; j == nil || j.thread != id || j.msg != "m9" {
		t.Fatalf("jump %+v", j)
	}
}
