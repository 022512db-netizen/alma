//go:build e2e

package app

// Opened again after the agent wrote more, the chat marks where the
// unread part begins.

import (
	"testing"
	"time"
)

func TestE2EHdcNewLine(t *testing.T) {
	for _, dark := range []bool{false, true} {
		scheme := "light"
		if dark {
			scheme = "dark"
		}
		t.Run(scheme, func(t *testing.T) {
			old := hdcSeenAt
			// Last looked at after the first reply, before the edits.
			hdcSeenAt = func(*App, string, string) int64 {
				return time.Date(2026, 11, 2, 10, 0, 10, 0, time.UTC).UnixMilli()
			}
			t.Cleanup(func() { hdcSeenAt = old })
			e := hdcE2ESetup(t, dark)
			tt := e.tt
			tt.Frame()
			e.until(t, "the line", func() bool { _, ok := tt.Find("New"); return ok })
			line, _ := tt.Find("New")
			reply := e.find(t, "Found it. The reset broadcast reuses thread_generating:false, so the sidebar treats it as a finished turn and re-sorts.")
			if line.Y <= reply.Y {
				t.Fatalf("the line is at %v, above the reply read before (%v)", line.Y, reply.Y)
			}
			shot(t, tt, "hdc-newline-"+scheme)
		})
	}
	t.Run("never looked", func(t *testing.T) {
		old := hdcSeenAt
		hdcSeenAt = func(*App, string, string) int64 { return 0 }
		t.Cleanup(func() { hdcSeenAt = old })
		e := hdcE2ESetup(t, false)
		tt := e.tt
		tt.Frame()
		e.until(t, "p1 transcript", func() bool { return tt.HasText("Found it.") })
		if _, ok := tt.Find("New"); ok {
			t.Fatal("a line in a chat never opened before")
		}
	})
}
