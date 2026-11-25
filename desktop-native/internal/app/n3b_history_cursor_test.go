package app

// The cursor stays drawn when the view shows history whose last lines are
// the live screen, and a view the user scrolled to the bottom of history
// goes back to the live screen once that changes (Discord: smithereens:
// the terminal's cursor "lost" now and then).

import (
	"strings"
	"testing"

	"github.com/yetone/alma/desktop-native/internal/herdr"
)

func TestN3bMarkedHistory(t *testing.T) {
	screen := "\x1b[0;32m~/src\x1b[0m via go\n$ "
	fs := herdr.ScreenState{Text: screen, Rows: 24, Cursor: &herdr.TerminalCursor{Row: 1, Col: 2, Visible: true}}
	live := n3bMarked(screen, true, fs)
	if !strings.Contains(live, herdr.CursorMark) {
		t.Fatal("no cursor on the live screen")
	}

	// History ending in the screen (its colors written otherwise): the
	// cursor on the screen's line in it.
	history := "old 1\nold 2\n\x1b[32m~/src\x1b[m via go   \n$"
	got := n3bMarked(history, false, fs)
	lines := strings.Split(got, "\n")
	if len(lines) != 4 || !strings.Contains(lines[3], herdr.CursorMark) {
		t.Fatalf("history's cursor = %q, want it on its last line", got)
	}
	for _, l := range lines[:3] {
		if strings.Contains(l, herdr.CursorMark) {
			t.Fatalf("cursor above the screen: %q", got)
		}
	}

	// History that ends otherwise (the screen moved on): no cursor.
	if got := n3bMarked("old 1\n~/src via go\n$ ls", false, fs); strings.Contains(got, herdr.CursorMark) {
		t.Errorf("stale history drew a cursor: %q", got)
	}
	// A hidden cursor stays hidden in history too.
	hidden := fs
	hidden.Cursor = &herdr.TerminalCursor{Row: 1, Col: 2, Visible: false}
	if got := n3bMarked(history, false, hidden); strings.Contains(got, herdr.CursorMark) {
		t.Errorf("hidden cursor drawn: %q", got)
	}
}

func TestN3bHistoryFollows(t *testing.T) {
	h := "old\n$ "
	st := &hdtScreenState{history: &h, historyVer: 3, pinned: true}
	// Landed at the bottom by itself (a history read on a screen that
	// fits): stays, even as the screen changes.
	st.n3bHistoryFollows(herdr.ScreenState{Version: 4})
	if st.history == nil {
		t.Fatal("history left without a scroll to its end")
	}
	// The user scrolled to its bottom: stays while the screen is the same…
	st.maxY, st.scrollY = 100, 100
	st.scrolled()
	st.n3bHistoryFollows(herdr.ScreenState{Version: 3})
	if st.history == nil {
		t.Fatal("history left while the screen was the same")
	}
	// …and goes live once it changed.
	st.n3bHistoryFollows(herdr.ScreenState{Version: 4})
	if st.history != nil {
		t.Fatal("the bottom of history stayed on an old screen")
	}

	// Scrolled up, reading history: stays.
	st.history, st.historyAtEnd = &h, false
	st.scrollY = 10
	st.scrolled()
	st.n3bHistoryFollows(herdr.ScreenState{Version: 9})
	if st.history == nil {
		t.Fatal("history left while being read")
	}
}
