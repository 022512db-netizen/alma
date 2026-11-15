//go:build e2e

package app

import (
	"testing"
	"time"
)

// ux58: a finished turn's last reply says how long the agent worked and,
// on hover, offers Copy (the whole reply) and its time. ux57: going back
// to a pane gets its chat back as it was.
func TestE2EUx58TurnFooter(t *testing.T) {
	for _, dark := range []bool{false, true} {
		scheme := "light"
		if dark {
			scheme = "dark"
		}
		e := hdcE2ESetup(t, dark)
		tt := e.tt
		e.until(t, "working transcript", func() bool { return tt.HasText("Keep the ledger merge-only") })
		first := e.a.hdcSt().store
		e.cur = "p2"
		tt.Frame()
		e.until(t, "idle transcript", func() bool { return tt.HasText("Run the tests") })
		if !tt.HasText("Worked for 1m 00s") {
			t.Fatalf("no worked-for line: %v", tt.Texts())
		}
		tt.Move(640, 5)
		e.idle(600 * time.Millisecond)
		shot(t, tt, "ux58-1-rest-"+scheme)
		r := e.find(t, "Worked for 1m 00s")
		tt.Move(r.X+r.W/2, r.Y-30)
		e.idle(600 * time.Millisecond)
		shot(t, tt, "ux58-2-hover-"+scheme)
		// The reply's Copy: the last one (the question's comes first).
		all := tt.FindAll("Copy")
		if len(all) < 2 {
			t.Fatalf("Copy buttons: %d", len(all))
		}
		cp := all[len(all)-1]
		tt.ClickAt(cp.X+cp.W/2, cp.Y+cp.H/2)
		e.idle(300 * time.Millisecond)
		if got := tt.Clipboard(); got == "" || got[:5] != "Added" {
			t.Fatalf("clipboard %q", got)
		}
		shot(t, tt, "ux58-3-copied-"+scheme)
		// Back to p1: the same store, its chat already there.
		e.cur = "p1"
		tt.Frame()
		if e.a.hdcSt().store != first {
			t.Fatal("p1's chat started over")
		}
		if !tt.HasText("Keep the ledger merge-only") {
			t.Fatalf("p1's chat not shown at once: %v", tt.Texts())
		}
	}
}
