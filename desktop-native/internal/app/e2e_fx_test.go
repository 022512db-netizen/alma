//go:build e2e

package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// TestE2EFxEmojiNav walks the picker's category nav with the keys, as
// emoji-picker-react does: Down from the field to the nav, Left/Right along
// it without wrapping, Enter scrolls to the category, Down into the grid, Up
// from its first row back to the nav, Up to the field, typing leaves the
// nav, and in search mode Down skips the nav.
func TestE2EFxEmojiNav(t *testing.T) {
	dnPrefsReset(t)
	a, tt, p, ws := pjE2ESetup(t)
	tt.SetDark(false)
	a.pjOpenProjectCard(ws)
	p.until(t, "card", 10*time.Second, tt, func() bool { return a.pj().card.data != nil })
	pjSettle(p, t, tt, 300*time.Millisecond)
	st := &a.pj().card
	st.ident.pop, st.ident.view, st.ident.emojiF = true, "", false
	pjSettle(p, t, tt, 400*time.Millisecond)
	em := &st.ident.emoji
	key := func(k ui.Key) { tt.Key(0, k); tt.Frame(); tt.Advance(50 * time.Millisecond) }

	key(ui.KeyDown)
	if !em.fxNav.on(em.Q) || em.fxNav.i != 1 || em.dnKbd.on {
		t.Fatalf("Down from the field: nav %+v grid %+v, want the first category button", em.fxNav, em.dnKbd)
	}
	key(ui.KeyLeft)
	if em.fxNav.i != 1 {
		t.Errorf("Left at the first button moved to %d", em.fxNav.i)
	}
	key(ui.KeyRight)
	key(ui.KeyRight)
	if em.fxNav.i != 3 {
		t.Errorf("Right, Right: button %d, want 3", em.fxNav.i)
	}
	pjSettle(p, t, tt, 300*time.Millisecond)
	shot(t, tt, "light-fx-emoji-nav-ring")
	for range len(szNavOrder) + 2 {
		key(ui.KeyRight)
	}
	if em.fxNav.i != len(szNavOrder) {
		t.Errorf("Right past the end: button %d, want %d", em.fxNav.i, len(szNavOrder))
	}
	// Enter on "Animals & Nature" scrolls to it.
	for em.fxNav.i > 3 {
		key(ui.KeyLeft)
	}
	key(ui.KeyEnter)
	pjSettle(p, t, tt, 300*time.Millisecond)
	if em.scroll.Y <= 0 {
		t.Errorf("Enter on %s did not scroll: %v", szNavOrder[2].key, em.scroll.Y)
	}
	key(ui.KeyDown)
	if em.fxNav.on(em.Q) || !em.dnKbd.on {
		t.Fatalf("Down from the nav: nav %+v grid %+v, want the first visible emoji", em.fxNav, em.dnKbd)
	}
	// Back to the top, then Up from the first row: the nav again.
	em.scroll.Y = 0
	em.fxNav, em.dnKbd.on = fxEmojiNav{}, false
	pjSettle(p, t, tt, 200*time.Millisecond)
	key(ui.KeyDown)
	key(ui.KeyDown)
	if !em.dnKbd.on || em.dnKbd.cat != 0 || em.dnKbd.k != 0 {
		t.Fatalf("Down, Down: grid %+v, want the first emoji", em.dnKbd)
	}
	key(ui.KeyUp)
	if em.dnKbd.on || !em.fxNav.on(em.Q) || em.fxNav.i != 1 {
		t.Errorf("Up from the first row: nav %+v grid %+v, want the nav", em.fxNav, em.dnKbd)
	}
	key(ui.KeyUp)
	if em.fxNav.on(em.Q) {
		t.Errorf("Up from the nav: still in the nav %+v", em.fxNav)
	}
	// Typing in the nav goes to the search.
	key(ui.KeyDown)
	tt.Type("cat")
	tt.Frame()
	pjSettle(p, t, tt, 300*time.Millisecond)
	if em.Q != "cat" || em.fxNav.on(em.Q) {
		t.Errorf("typing from the nav: q %q nav %+v", em.Q, em.fxNav)
	}
	// Searching: Down goes straight to the first result.
	key(ui.KeyDown)
	if !em.dnKbd.on || em.fxNav.on(em.Q) {
		t.Errorf("Down while searching: nav %+v grid %+v, want the first result", em.fxNav, em.dnKbd)
	}
	key(ui.KeyUp)
	if em.dnKbd.on || em.fxNav.on(em.Q) {
		t.Errorf("Up from the results' first row: nav %+v grid %+v, want the field", em.fxNav, em.dnKbd)
	}
	pjSettle(p, t, tt, 200*time.Millisecond)
	shot(t, tt, "light-fx-emoji-search")
}
