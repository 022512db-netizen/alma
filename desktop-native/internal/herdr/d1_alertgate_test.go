package herdr

import (
	"testing"
	"time"
)

// desktop-alerts.test.ts (ce7e9fa3): one toast per change however many
// reports, and no repeat of the same words within two minutes.
func TestD1AlertGate(t *testing.T) {
	now := time.Unix(1000, 0)
	g := &AlertGate{Now: func() time.Time { return now }}
	al := func(key, body string) Alert {
		return Alert{Key: key, Title: "Fix the build", Body: body, CTA: "Open", Path: "/agents/local/p1"}
	}
	if !g.Allow(al("h:p1:done", "All tests pass."), "") {
		t.Fatal("first alert refused")
	}
	if g.Allow(al("h:p1:done", "Finished"), "") {
		t.Fatal("same key within 5s shown twice")
	}
	now = now.Add(30 * time.Second)
	if g.Allow(al("h:p1:done", "All tests pass."), "") {
		t.Fatal("same words within 2min shown again")
	}
	if !g.Allow(al("h:p1:done", "Deployed."), "") {
		t.Fatal("new words refused")
	}
	now = now.Add(3 * time.Minute)
	if !g.Allow(al("h:p1:done", "All tests pass."), "") {
		t.Fatal("same words after 2min refused")
	}
	other := al("h:p2:blocked", "x")
	other.Path = "/agents/local/p2"
	if !g.Allow(other, "/agents/local/p1") {
		t.Fatal("other path refused")
	}
	if g.Allow(al("h:p3:blocked", "y"), "/agents/local/p1") {
		t.Fatal("focused agent alerted")
	}
}
