//go:build e2e

package app

// The terminal screen's classic bar (Windows, Linux), against Chromium
// 151's measured there (z6_termbar.go, z6-out/q1): the 10px gutter, the
// always-on thumb, the arrows' 40px steps that repeat while held, the
// track's page and the hovered thumb's color.

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/herdr"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

func TestE2EZ6TermBarClassic(t *testing.T) {
	old := ui.ScrollbarsOnScroll
	ui.ScrollbarsOnScroll = false
	defer func() { ui.ScrollbarsOnScroll = old }()
	f := hdtLoadFixtures(t)
	srv := hdtFakeHost(t, f)
	pane := &hdtPane{HostID: herdr.LocalHostID, HostName: "This Mac", ID: "p1", AgentStatus: "idle", Backend: &herdr.Backend{HostID: herdr.LocalHostID, Base: srv.URL}}
	a, p, tt := hdtE2E(t, 1014, 742, func(a *App, c *ui.Context, pal *theme.Palette) {
		ui.Column(c).Grow(1).FillHeight().Children(func() { a.hdtScreen(c, pal, pane) })
	})
	key := pane.HostID + "|" + pane.ID
	px := func(x, y float32) [3]uint8 {
		img := tt.Image()
		s := float32(img.Bounds().Dx()) / 1014
		o := img.PixOffset(int(x*s), int(y*s))
		return [3]uint8{img.Pix[o], img.Pix[o+1], img.Pix[o+2]}
	}
	for _, scheme := range []string{"light", "dark"} {
		a.themeSetting = scheme
		tt.SetDark(scheme == "dark")
		p.until(t, "the screen", 10*time.Second, tt, func() bool {
			st := a.hdt().screens[key]
			return st != nil && st.feed.State().Text != ""
		})
		tt.Move(400, 300)
		hdtSettle(p, tt, 500*time.Millisecond)
		st := a.hdt().screens[key]
		for i := 0; i < 6; i++ {
			tt.Scroll(300, 200, 0, -2000)
			hdtSettle(p, tt, 250*time.Millisecond)
		}
		hdtSettle(p, tt, 600*time.Millisecond)
		if st.maxY <= 400 {
			t.Fatalf("%s: too little to scroll (%v)", scheme, st.maxY)
		}
		st.scrollY = st.maxY / 2
		st.pinned = false
		tt.Move(400, 300)
		hdtSettle(p, tt, 200*time.Millisecond)

		// Always on, with no scroll or hover: the thumb in the gutter's middle.
		tt.Advance(3 * time.Second)
		hdtSettle(p, tt, 60*time.Millisecond)
		gx := st.viewW - z6cbGutter
		s, l := st.z6cbThumb(st.viewH)
		by := (s + l + st.viewH - z6cbArrow) / 2 // the track below the thumb
		if s-z6cbArrow > st.viewH-z6cbArrow-s-l {
			by = (z6cbArrow + s) / 2
		}
		bg := px(gx+5, by)
		t.Logf("%s: view %vx%v maxY %v thumb %v+%v", scheme, st.viewW, st.viewH, st.maxY, s, l)
		if c := px(gx+5, s+l/2); c == bg {
			t.Errorf("%s: no thumb at rest (%v)", scheme, c)
		}
		if c := px(gx+0.5, s+l/2); c != bg {
			t.Errorf("%s: thumb wider than 6 (%v at the gutter's edge)", scheme, c)
		}
		if c := px(gx+5, 5); c == bg {
			t.Errorf("%s: no up arrow (%v)", scheme, c)
		}
		shot(t, tt, "z6-termbar-"+scheme)
		rest := px(gx+5, s+l/2)

		// Hover darkens the thumb (#5a5a5a / #bdb9bb).
		tt.Move(gx+5, s+l/2)
		hdtSettle(p, tt, 60*time.Millisecond)
		want := [3]uint8{90, 90, 90}
		if scheme == "dark" {
			want = [3]uint8{189, 185, 187}
		}
		if c := px(gx+5, s+l/2); c != want {
			t.Errorf("%s: hovered thumb %v, want %v (rest %v)", scheme, c, want, rest)
		}
		shot(t, tt, "z6-termbar-hover-"+scheme)

		// The down arrow: one click is 40px.
		from := st.scrollY
		tt.Press(gx+5, st.viewH-5)
		tt.Release(gx+5, st.viewH-5)
		hdtSettle(p, tt, 100*time.Millisecond)
		if d := st.scrollY - from; d != z6cbStep {
			t.Errorf("%s: down arrow scrolled %v", scheme, d)
		}
		// Held, it repeats every 50ms after 250ms.
		st.scrollY = 0
		hdtSettle(p, tt, 60*time.Millisecond)
		from = st.scrollY
		t0 := tt.Now()
		tt.Press(gx+5, st.viewH-5)
		for tt.Now().Sub(t0) < 600*time.Millisecond {
			hdtSettle(p, tt, 20*time.Millisecond)
		}
		held := tt.Now().Sub(t0)
		tt.Release(gx+5, st.viewH-5)
		hdtSettle(p, tt, 60*time.Millisecond)
		steps := int(st.scrollY-from) / z6cbStep
		wantSteps := 1 + int((held-z6cbDelay)/z6cbRepeat) + 1
		if steps < wantSteps-2 || steps > wantSteps+1 || int(st.scrollY-from)%z6cbStep != 0 {
			t.Errorf("%s: held %v down arrow scrolled %v (%d steps, want ~%d)", scheme, held, st.scrollY-from, steps, wantSteps)
		}
		// The up arrow.
		from = st.scrollY
		tt.Press(gx+5, 5)
		tt.Release(gx+5, 5)
		hdtSettle(p, tt, 60*time.Millisecond)
		if d := from - st.scrollY; d != z6cbStep {
			t.Errorf("%s: up arrow scrolled %v", scheme, d)
		}
		// The track below the thumb pages: max(87.5%, h−40).
		s, l = st.z6cbThumb(st.viewH)
		from = st.scrollY
		ty := min(s+l+40, st.viewH-z6cbArrow-3)
		tt.Press(gx+5, ty)
		tt.Release(gx+5, ty)
		hdtSettle(p, tt, 60*time.Millisecond)
		if d, w := st.scrollY-from, min(z6PageStep(st.viewH), st.maxY-from); d != w {
			t.Errorf("%s: track click scrolled %v, want %v", scheme, d, w)
		}
		// A drag of the thumb scrolls and selects nothing.
		s, l = st.z6cbThumb(st.viewH)
		from = st.scrollY
		tt.Press(gx+5, s+l/2)
		for i := 1; i <= 4; i++ {
			tt.Move(gx+5, s+l/2-float32(i)*20)
			hdtSettle(p, tt, 30*time.Millisecond)
		}
		tt.Release(gx+5, s+l/2-80)
		hdtSettle(p, tt, 60*time.Millisecond)
		if st.scrollY >= from {
			t.Errorf("%s: dragging the thumb up did not scroll (%v → %v)", scheme, from, st.scrollY)
		}
		if st.sel.on && !st.sel.empty() {
			t.Errorf("%s: the bar selected text", scheme)
		}
		tt.Move(400, 300)
		for i := 0; i < 8; i++ {
			tt.Scroll(300, 200, 0, 4000)
			hdtSettle(p, tt, 120*time.Millisecond)
		}
	}
}

// The macOS overlay thumb widens 6→9 when the pointer takes it, ~100ms
// on and over 200ms, as AppKit's in Chromium (z6WideW).
func TestE2EZ6TermBarWiden(t *testing.T) {
	old := ui.ScrollbarsOnScroll
	ui.ScrollbarsOnScroll = true
	defer func() { ui.ScrollbarsOnScroll = old }()
	f := hdtLoadFixtures(t)
	srv := hdtFakeHost(t, f)
	pane := &hdtPane{HostID: herdr.LocalHostID, HostName: "This Mac", ID: "p1", AgentStatus: "idle", Backend: &herdr.Backend{HostID: herdr.LocalHostID, Base: srv.URL}}
	a, p, tt := hdtE2E(t, 1014, 742, func(a *App, c *ui.Context, pal *theme.Palette) {
		ui.Column(c).Grow(1).FillHeight().Children(func() { a.hdtScreen(c, pal, pane) })
	})
	key := pane.HostID + "|" + pane.ID
	p.until(t, "the screen", 10*time.Second, tt, func() bool {
		st := a.hdt().screens[key]
		return st != nil && st.feed.State().Text != ""
	})
	st := a.hdt().screens[key]
	for i := 0; i < 6; i++ {
		tt.Scroll(300, 200, 0, -2000)
		hdtSettle(p, tt, 250*time.Millisecond)
	}
	tt.Scroll(300, 200, 0, 60)
	tt.Frame()
	s, l := st.thumb(st.viewH)
	y := s + l/2
	// width is the painted thumb's width in DIP on row y.
	width := func() (float32, float32) {
		tt.Frame()
		img := tt.Image()
		sc := float32(img.Bounds().Dx()) / 1014
		py := int(y * sc)
		lo, hi := -1, -1
		for x := int((st.viewW - 14) * sc); x < img.Bounds().Dx(); x++ {
			o := img.PixOffset(x, py)
			if img.Pix[o] < 245 {
				if lo < 0 {
					lo = x
				}
				hi = x
			}
		}
		if lo < 0 {
			return 0, 0
		}
		return float32(hi-lo+1) / sc, st.viewW - float32(hi+1)/sc
	}
	tt.Move(st.viewW-4, y)
	tt.Advance(40 * time.Millisecond)
	if w, in := width(); w != hdtBarW || in != hdtBarInset {
		t.Errorf("at 40ms the thumb is %v wide, %v in; want 6, 1", w, in)
	}
	tt.Advance(160 * time.Millisecond)
	if w, _ := width(); w <= hdtBarW || w >= hdtBarWideW {
		t.Errorf("at 200ms the thumb is %v wide; want between 6 and 9", w)
	}
	tt.Advance(200 * time.Millisecond)
	if w, in := width(); w != hdtBarWideW || in != hdtBarWideIn {
		t.Errorf("at 400ms the thumb is %v wide, %v in; want 9, 2", w, in)
	}
}
