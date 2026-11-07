package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestFxEmojiNavKeys(t *testing.T) {
	st := &szEmojiState{}
	grid, clicked := 0, -1
	key := func(k ui.Key) bool {
		return fxEmojiNavKey(st, ui.TextKey{Key: k}, func() { grid++ }, func(i int) { clicked = i })
	}
	if !key(ui.KeyDown) || !st.fxNav.on("") || st.fxNav.i != 1 {
		t.Fatalf("Down from the field: %+v", st.fxNav)
	}
	key(ui.KeyLeft)
	if st.fxNav.i != 1 {
		t.Errorf("Left wrapped to %d", st.fxNav.i)
	}
	for range 20 {
		key(ui.KeyRight)
	}
	if st.fxNav.i != len(szNavOrder) {
		t.Errorf("Right stops at the last button: %d", st.fxNav.i)
	}
	key(ui.KeyEnter)
	if clicked != len(szNavOrder)-1 {
		t.Errorf("Enter clicked %d", clicked)
	}
	key(ui.KeyDown)
	if st.fxNav.on("") || grid != 1 {
		t.Errorf("Down to the grid: nav %+v grid %d", st.fxNav, grid)
	}
	// Up from the nav: the field, which Down leaves again for the nav.
	fxEmojiNavEnter(st)
	key(ui.KeyUp)
	if st.fxNav.on("") {
		t.Errorf("Up stays in the nav")
	}
	// Searching: Down is the grid's (the first result).
	st.Q = "cat"
	if key(ui.KeyDown) || st.fxNav.on(st.Q) {
		t.Errorf("Down while searching went to the nav")
	}
	// Typing in the nav changes the query: the nav lets go.
	st.Q = ""
	fxEmojiNavEnter(st)
	st.Q = "d"
	if st.fxNav.on(st.Q) {
		t.Errorf("the nav kept the focus after typing")
	}
	// The grid's cursor owns the arrows while on.
	st.Q, st.fxNav = "", fxEmojiNav{}
	st.dnKbd.on = true
	if key(ui.KeyDown) {
		t.Errorf("Down in the grid went to the nav")
	}
}
