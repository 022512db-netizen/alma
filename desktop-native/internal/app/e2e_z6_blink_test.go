//go:build e2e

package app

// The cursor's blink starts over only when TerminalRow's key changes: the
// cursor row drawing something else, not a frame that redraws other rows
// or the same row in another face (rowKeys/rowSignature).

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/herdr"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

func TestE2EZ6BlinkKey(t *testing.T) {
	theme.RegisterFonts()
	st := &hdtScreenState{cache: map[string]*hdtRow{}}
	lay := func(text, family string, size float32) {
		st.rows = hdtRows(st.cache, herdr.WithCursor(text, 1, 2), family, size, 1, st.rows)
		st.n3bCursorRow()
	}
	start := time.Unix(1000, 0)
	lay("top\n$ ls\nend", theme.FontMono, 13)
	if st.n3b.curRow == nil {
		t.Fatal("no cursor row")
	}
	st.n3b.blinkFrom = start
	lay("other top\n$ ls\nmore end", theme.FontMono, 13)
	if st.n3b.blinkFrom != start {
		t.Error("a frame redrawing the other rows restarted the blink")
	}
	lay("other top\n$ ls\nmore end", theme.FontMono, 15)
	if st.n3b.blinkFrom != start {
		t.Error("the same row in another size restarted the blink")
	}
	lay("other top\n$ lsx\nmore end", theme.FontMono, 15)
	if !st.n3b.blinkFrom.IsZero() {
		t.Error("a redrawn cursor row kept the blink")
	}
}

// TestE2EZ6PageKeysRef holds Page Up/Down to the Electron reference's
// scrollTop log (ga2-out/ref/n3b-log.json, n3b-ref.mjs re-recorded against
// origin 72b45f7d's renderer, light and dark alike): Page Up at the top
// shows the history at its end, 535 of 535 in a 742 box (rowPitch: 13px at
// 2x is 16.5px a row since 36779397; 516 before, at 16.25); the second
// goes to 0; twelve Page Downs end on the live screen.
func TestE2EZ6PageKeysRef(t *testing.T) {
	e := n3bScreenSetup(t, false)
	tt, p := e.tt, e.p
	st := e.ready(t)
	tt.ClickAt(100, 652)
	hdtSettle(p, tt, 300*time.Millisecond)
	tt.Key(0, ui.KeyPageUp)
	p.until(t, "the history", 10*time.Second, tt, func() bool { return st.history != nil })
	hdtSettle(p, tt, 800*time.Millisecond)
	t.Logf("pageUp1 top %v max %v h %v", st.scrollY, st.maxY, st.viewH)
	if hdsAbs(st.maxY-535) > 1.5 || hdsAbs(st.scrollY-st.maxY) > 1.5 || hdsAbs(st.viewH-742) > 1.5 {
		t.Errorf("pageUp1 = top %v max %v h %v, want 535/535/742", st.scrollY, st.maxY, st.viewH)
	}
	tt.Key(0, ui.KeyPageUp)
	hdtSettle(p, tt, 300*time.Millisecond)
	if st.scrollY != 0 {
		t.Errorf("pageUp2 top = %v, want 0", st.scrollY)
	}
	for i := 0; i < 12; i++ {
		tt.Key(0, ui.KeyPageDown)
		hdtSettle(p, tt, 120*time.Millisecond)
	}
	if st.history != nil || !st.pinned {
		t.Errorf("after 12 Page Downs: history %v, pinned %v; want the live screen", st.history != nil, st.pinned)
	}
}
