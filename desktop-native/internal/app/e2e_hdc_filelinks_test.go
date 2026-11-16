//go:build e2e

package app

// A file the agent names in code opens in the editor, at its line.

import (
	"strings"
	"testing"
	"time"
)

func TestE2EHdcFileLinks(t *testing.T) {
	for _, dark := range []bool{false, true} {
		scheme := "light"
		if dark {
			scheme = "dark"
		}
		t.Run(scheme, func(t *testing.T) {
			old, oldOpen := hdcIsFile, edOpenAt
			hdcIsFile = func(p string) bool { return strings.HasSuffix(p, "/Chat.test.tsx") }
			var opened []string
			edOpenAt = func(id, path string, line, col int) error {
				opened = append(opened, path)
				return nil
			}
			t.Cleanup(func() { hdcIsFile, edOpenAt = old, oldOpen })
			hdcLinkedMu.Lock()
			hdcLinked = map[string]hdcLinkedText{} // earlier tests saw this reply with no file there
			hdcLinkedMu.Unlock()
			e := hdcE2ESetup(t, dark)
			tt := e.tt
			e.cur = "p2"
			tt.Frame()
			e.until(t, "p2 transcript", func() bool { return tt.HasText("Chat.test.tsx") })
			shot(t, tt, "hdc-filelink-"+scheme)
			r := e.find(t, "Chat.test.tsx")
			tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
			e.idle(300 * time.Millisecond)
			if len(opened) != 1 || opened[0] != "/Users/me/alma/Chat.test.tsx" {
				t.Fatalf("opened %q; want the file in the pane's folder", opened)
			}
			// Code that names no file here stays code.
			r = e.find(t, "Added isTurnTransition coverage in Chat.test.tsx. All 14 tests pass.")
			tt.ClickAt(r.X+90, r.Y+r.H/2) // on isTurnTransition
			e.idle(300 * time.Millisecond)
			if len(opened) != 1 {
				t.Fatalf("plain code opened %q", opened)
			}
		})
	}
}
