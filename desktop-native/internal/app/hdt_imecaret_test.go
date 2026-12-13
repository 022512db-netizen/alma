package app

import (
	"testing"

	"github.com/yetone/alma/desktop-native/internal/herdr"
)

// The input method composes at the terminal's cursor, not at the view's
// bottom left or the last click (X: @soidasoidakenvx).
func TestHdtCursorCaret(t *testing.T) {
	plain := &hdtRow{runs: []hdtRun{{x: 0, w: 80}}}
	cur := &hdtRow{runs: []hdtRun{{x: 0, w: 24}, {x: 24, w: 8, style: herdr.AnsiStyle{Cursor: true}}, {x: 32, w: 40}}}
	st := &hdtScreenState{rows: []*hdtRow{plain, plain, cur, plain}, metrics: hdtMetrics{lh: 16}, top: hdtPadTop}
	st.n3bCursorRow()
	r, ok := st.cursorCaret(400)
	if !ok || r.X != hdtPadX+24 || r.Y != hdtPadTop+2*16 || r.H != 16 {
		t.Fatalf("caret %+v %v", r, ok)
	}
	st.scrollY, st.scrollX = 16, 4
	if r, _ := st.cursorCaret(400); r.X != hdtPadX+20 || r.Y != hdtPadTop+16 {
		t.Fatalf("scrolled caret %+v", r)
	}
	st.scrollY = 200
	if _, ok := st.cursorCaret(400); ok {
		t.Fatal("a cursor scrolled out of view is no caret")
	}
	st.rows = []*hdtRow{plain}
	st.n3bCursorRow()
	if _, ok := st.cursorCaret(400); ok {
		t.Fatal("no cursor on screen")
	}
}
