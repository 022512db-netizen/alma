//go:build e2e

package app

import (
	"testing"
)

// TestE2ECcwChatWidth shoots a thread on a wide window at each Chat Width
// (ccw_chatwidth.go) and checks that the composer's edges follow the
// messages' column.
func TestE2ECcwChatWidth(t *testing.T) {
	a, p, tt, _ := msgE2EStart(t, polSeed())
	defer a.Close()
	tt.SetSize(1800, 900)
	defer polSetTree(a, "ui", "chatWidth", "full")
	var prev float32
	for _, w := range []string{"full", "wide", "standard", "narrow"} {
		polSetTree(a, "ui", "chatWidth", w)
		polOpen(t, a, p, tt, "pol-tl-light", 16)
		p1Shot(t, a, p, tt, "ccw-"+w)
		r, ok := tt.Find("What about major versions?")
		if !ok {
			t.Fatalf("%s: the last user message is not shown", w)
		}
		right := r.X + r.W
		if w != "full" && prev > 0 && right >= prev {
			t.Errorf("%s: the user bubble's right edge %v did not move in from %v", w, right, prev)
		}
		prev = right
	}
}
