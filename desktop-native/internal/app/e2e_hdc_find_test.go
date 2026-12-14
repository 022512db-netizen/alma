//go:build e2e

package app

// ⌘F over an agent's chat finds in it: the bar counts the matches in what
// the user said and the agent answered, starts at the latest, marks the
// current one, and steps through them.

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestE2EHdcFind(t *testing.T) {
	for _, dark := range []bool{false, true} {
		scheme := "light"
		if dark {
			scheme = "dark"
		}
		t.Run(scheme, func(t *testing.T) {
			e := hdcE2ESetup(t, dark)
			a, tt := e.a, e.tt
			e.until(t, "transcript", func() bool { return tt.HasText("Keep the ledger merge-only") })
			a.hdcFindFrame() // the test's view has no frame end: the chat was built
			if !a.findKey(false) || !a.find.open {
				t.Fatalf("⌘F over the agent chat did not open find")
			}
			e.idle(300 * time.Millisecond)
			if !tt.HasText("Find in chat") {
				t.Fatalf("no find bar")
			}
			tt.Type("sidebar")
			e.idle(500 * time.Millisecond)
			if n := len(a.find.hits); n != 2 || !tt.HasText("2/2") {
				t.Fatalf("hits %d idx %d; want 2, at the latest", n, a.find.idx)
			}
			if h := a.find.hits[a.find.idx]; h.id != "a1" || a.find.revealKey == "" {
				t.Fatalf("current %+v reveal %q; want the reply's match, marked", h, a.find.revealKey)
			}
			shot(t, tt, "hdc-find-"+scheme)
			tt.Key(0, ui.KeyEnter)
			// Mid-pop: the match find moved to grows for a moment (X: @JonahFu).
			for i := 0; i < 4; i++ {
				tt.Advance(16 * time.Millisecond)
				tt.Frame()
			}
			shot(t, tt, "hdc-find-pop-"+scheme)
			e.idle(300 * time.Millisecond)
			if h := a.find.hits[a.find.idx]; h.id != "u1" || !tt.HasText("1/2") {
				t.Fatalf("Enter: current %+v; want the user's message", h)
			}
			tt.Key(ui.Shift, ui.KeyEnter)
			e.idle(300 * time.Millisecond)
			if a.find.idx != 1 {
				t.Fatalf("Shift+Enter: idx %d", a.find.idx)
			}
			tt.Key(0, ui.KeyEscape)
			e.idle(300 * time.Millisecond)
			if a.find.open || tt.HasText("Find in chat") {
				t.Fatalf("Escape left the bar open")
			}
			// The chat gone, find there closes with it, and ⌘F is the
			// palette's again.
			a.hdcFindFrame()
			a.hdcFindFrame()
			if a.findKey(false) {
				t.Fatalf("⌘F took the key with no chat or thread showing")
			}
		})
	}
}
