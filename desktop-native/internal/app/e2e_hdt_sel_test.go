//go:build e2e

package app

// The screen's terminal manners: wide characters on the cell grid, a
// double click's word, a triple click's line and the overlay scroll bar,
// which a drag scrolls.

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/herdr"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

func TestE2EHdtScreenSel(t *testing.T) {
	// z6: the overlay bar on every OS here; the classic bar (Windows,
	// Linux) is TestE2EZ6TermBarClassic's.
	oldBars := ui.ScrollbarsOnScroll
	ui.ScrollbarsOnScroll = true
	defer func() { ui.ScrollbarsOnScroll = oldBars }()
	f := hdtLoadFixtures(t)
	f.Screen += "\r\n中文宽字符 | wide\r\nabcdefghij | narrow\r\n🙂👍 ok    | emoji"
	srv := hdtFakeHost(t, f)
	pane := &hdtPane{HostID: herdr.LocalHostID, HostName: "This Mac", ID: "p1", AgentStatus: "idle", Backend: &herdr.Backend{HostID: herdr.LocalHostID, Base: srv.URL}}
	a, p, tt := hdtE2E(t, 1014, 742, func(a *App, c *ui.Context, pal *theme.Palette) {
		ui.Column(c).Grow(1).FillHeight().Children(func() { a.hdtScreen(c, pal, pane) })
	})
	key := pane.HostID + "|" + pane.ID
	// at is the middle of rune i of the row holding sub, in the window.
	at := func(st *hdtScreenState, sub string, k int) (float32, float32, int) {
		for r, rw := range st.rows {
			if i := strings.Index(string(rw.text), sub); i >= 0 {
				i = len([]rune(string(rw.text)[:i])) + k
				x := hdtPadX - st.scrollX + (rw.xs[i]+rw.xs[i+1])/2
				y := hdtPadTop - st.scrollY + (float32(r)+0.5)*st.metrics.lh
				return x, y, r
			}
		}
		t.Fatalf("no row with %q", sub)
		return 0, 0, 0
	}
	for _, scheme := range []string{"light", "dark"} {
		a.themeSetting = scheme
		tt.SetDark(scheme == "dark")
		p.until(t, "the screen", 10*time.Second, tt, func() bool {
			st := a.hdt().screens[key]
			return st != nil && strings.Contains(st.feed.State().Text, "narrow")
		})
		tt.Move(2, 2)
		hdtSettle(p, tt, 500*time.Millisecond)
		st := a.hdt().screens[key]

		// Origin's TerminalText is whitespace-pre font-mono spans with no
		// cell grid (m2_hdt_text.go): ASCII keeps the mono pitch, while a
		// CJK or emoji fallback glyph takes its own advance, so the bars
		// may drift as they do in Electron. Each row still runs forward.
		x0, _, _ := at(st, "abcdefghij", 0)
		x9, _, _ := at(st, "abcdefghij", 9)
		pitch := (x9 - x0) / 9
		for k := 1; k < 10; k++ {
			if x, _, _ := at(st, "abcdefghij", k); hdsAbs(x-x0-float32(k)*pitch) > 0.5 {
				t.Errorf("%s: ascii off the mono pitch at %d: %v vs %v", scheme, k, x, x0+float32(k)*pitch)
			}
		}
		for _, sub := range []string{"中文宽字符 | wide", "🙂👍 ok    | emoji"} {
			prev := float32(-1)
			for k := range []rune(sub) {
				x, _, _ := at(st, sub, k)
				if x <= prev {
					t.Errorf("%s: %q runs backward at rune %d: %v <= %v", scheme, sub, k, x, prev)
				}
				prev = x
			}
		}
		shot(t, tt, "hdt-screen-cjk-"+scheme)

		// A double click takes the word as Chromium parts it: "." splits
		// letters (x3_termword.go).
		x, y, _ := at(st, "README.md", 3)
		tt.ClickAt(x, y)
		tt.ClickAt(x, y)
		hdtSettle(p, tt, 200*time.Millisecond)
		if got := st.selText(); got != "README" {
			t.Errorf("%s: double click took %q", scheme, got)
		}
		shot(t, tt, "hdt-screen-word-"+scheme)

		// A triple click takes the line.
		hdtSettle(p, tt, 800*time.Millisecond)
		x, y, r := at(st, "| narrow", 2)
		tt.ClickAt(x, y)
		tt.ClickAt(x, y)
		tt.ClickAt(x, y)
		hdtSettle(p, tt, 200*time.Millisecond)
		want := string(st.rows[r].text) // z6: as Chromium, spaces kept and the line break taken
		if r+1 < len(st.rows) {
			want += "\n"
		}
		if got := st.selText(); got != want {
			t.Errorf("%s: triple click took %q, want %q", scheme, got, want)
		}
		shot(t, tt, "hdt-screen-line-"+scheme)
		tt.Key(0, ui.KeyEscape)
		tt.SetFocused(false)
		tt.SetFocused(true)
		st.sel = hdtSel{}

		// Up into the scrollback, then a little down: the bar shows.
		for i := 0; i < 6; i++ {
			tt.Scroll(300, 200, 0, -2000)
			hdtSettle(p, tt, 250*time.Millisecond)
		}
		hdtSettle(p, tt, 600*time.Millisecond)
		if st.maxY <= 0 {
			t.Fatalf("%s: nothing to scroll", scheme)
		}
		tt.Scroll(300, 200, 0, 120)
		hdtSettle(p, tt, 60*time.Millisecond)
		shot(t, tt, "hdt-screen-bar-"+scheme)
		// The bar fades out 530+200ms after the scroll, and hover alone
		// does not bring it back (Chromium's macOS overlay bar).
		tt.Advance(time.Second)
		hdtSettle(p, tt, 100*time.Millisecond)
		if st.barS.hover || st.barS.dragging || st.barShows(st.now.Add(800*time.Millisecond)) {
			t.Errorf("%s: the bar is held", scheme)
		}
		s, l := st.thumb(st.viewH)
		bx := st.viewW - 5
		if ui.ScrollbarsOnScroll {
			tt.Move(bx, s+l/2)
			hdtSettle(p, tt, 60*time.Millisecond)
			if st.barS.hover {
				t.Errorf("%s: hover alone took the hidden bar", scheme)
			}
			tt.Move(500, 300)
			tt.Scroll(300, 200, 0, 40)
			hdtSettle(p, tt, 60*time.Millisecond)
			s, l = st.thumb(st.viewH)
		}
		// On the track while it shows it widens, held; a drag of the thumb scrolls.
		tt.Move(bx, s+l/2)
		hdtSettle(p, tt, 60*time.Millisecond)
		if !st.barS.hover {
			t.Errorf("%s: the bar is not hovered", scheme)
		}
		hdtSettle(p, tt, 900*time.Millisecond)
		if !st.barShows(st.now.Add(900 * time.Millisecond)) {
			t.Errorf("%s: the hovered bar faded", scheme)
		}
		shot(t, tt, "hdt-screen-bar-hover-"+scheme)
		from := st.scrollY
		tt.Press(bx, s+l/2)
		for i := 1; i <= 6; i++ {
			tt.Move(bx, s+l/2+float32(i)*20)
			hdtSettle(p, tt, 30*time.Millisecond)
		}
		shot(t, tt, "hdt-screen-bar-drag-"+scheme)
		tt.Release(bx, s+l/2+120)
		hdtSettle(p, tt, 60*time.Millisecond)
		if st.scrollY <= from {
			t.Errorf("%s: dragging the thumb down did not scroll (%v → %v)", scheme, from, st.scrollY)
		}
		if st.sel.on && !st.sel.empty() {
			t.Errorf("%s: the bar's drag selected text", scheme)
		}
		tt.Move(500, 300)
		for i := 0; i < 8; i++ {
			tt.Scroll(300, 200, 0, 4000)
			hdtSettle(p, tt, 120*time.Millisecond)
		}
	}
}
