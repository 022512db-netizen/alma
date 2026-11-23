//go:build e2e

package app

import (
	"testing"
	"time"
)

// A file link clicked in a side chat (a split pane, built with current
// swapped to the side chat's thread) opened the dock bound to the side
// chat; once the pane restored current the dock sat on "Preparing
// workspace…" for good (Lifesign). The dock belongs to the routed thread,
// and a binding left on another thread heals.
func TestE2EArtDockBindsTheRoutedThreadFromASidePane(t *testing.T) {
	e := artE2ESetup(t, false)
	a := e.a
	s := a.artS()
	e.wait(t, "workspace bound", func() bool { return a.artReady() })
	main := a.current

	a.artSetOpen(false)
	e.idle(400 * time.Millisecond)
	// What a click in the side pane's message list runs.
	a.routed, a.current = main, "side-chat-thread"
	a.artOpenFile("notes.md")
	a.routed, a.current = "", main
	if !s.open {
		t.Fatal("file link did not open the dock")
	}
	e.wait(t, "dock ready for the routed thread", func() bool { return a.artReady() })

	// A binding left on another thread rebinds by itself.
	s.threadID = "side-chat-thread"
	e.wait(t, "stale binding healed", func() bool { return a.artReady() && s.threadID == main })
}
