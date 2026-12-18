//go:build e2e

package app

import (
	"testing"
	"time"
)

// TestE2EHdcReplies: after a finished turn the composer offers Claude
// Code's own suggestion first, then the replies the host's tool model
// wrote, side by side in one row.
func TestE2EHdcReplies(t *testing.T) {
	t.Cleanup(func() { hdcFakeReplies = "" })
	hdcFakeReplies = `{"replies":["Commit and push it","Run the full suite on mac1"],"made":true}`
	for _, dark := range []bool{false, true} {
		e := hdcE2ESetup(t, dark)
		tt := e.tt
		e.cur = "p2"
		tt.Frame()
		e.until(t, "reply chips", func() bool {
			return tt.HasText("Run the tests") && tt.HasText("Commit and push it") && tt.HasText("Run the full suite on mac1")
		})
		tt.Move(640, 5)
		e.idle(1200 * time.Millisecond)
		shot(t, tt, "replies-"+map[bool]string{false: "light", true: "dark"}[dark])
		s, r1, r2 := e.find(t, "Run the tests"), e.find(t, "Commit and push it"), e.find(t, "Run the full suite on mac1")
		if !(s.X < r1.X && r1.X < r2.X) || s.Y != r1.Y || r1.Y != r2.Y {
			t.Fatalf("chips not one row, suggestion first: %+v %+v %+v", s, r1, r2)
		}
		e.a.Close()
	}
}
