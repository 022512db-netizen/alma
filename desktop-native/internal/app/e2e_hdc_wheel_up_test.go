//go:build e2e

package app

// At the end of a long herdr chat, a notch of a mouse wheel up scrolls it
// up: the first one too, not only the ones after (X: @heyedisonwong).

import (
	"testing"
	"time"
)

func TestE2EHdcWheelUpFromEnd(t *testing.T) {
	m := hdcMoSetup(t)
	m.tt.SetScale(2)
	m.tt.SetRefreshRate(120)
	m.tt.SetFocused(true)
	m.p.until(t, "the fixture", 20*time.Second, m.tt, func() bool { return len(m.state().Items) > 0 })
	items := hdcLongItems(0, 12)
	go func() { m.feed <- map[string]any{"type": "items", "items": items} }()
	m.p.until(t, "the session", 20*time.Second, m.tt, func() bool {
		its := m.state().Items
		return len(its) > 0 && its[len(its)-1].ID == "a11"
	})
	settle := func(n int) {
		for i := 0; i < n; i++ {
			m.drain()
			m.tt.Advance(8 * time.Millisecond)
			m.tt.Frame()
		}
	}
	settle(200) // past the in-place hold, the composer settled
	ps := m.a.hdcSt().panes["local:p1"]
	if ps == nil {
		t.Fatalf("no pane state")
	}
	sc := &ps.scroll
	if sc.MaxY < 1000 || sc.Y < sc.MaxY-0.5 || !ps.following {
		t.Fatalf("not at the end of a long chat: y %v of %v, following %v", sc.Y, sc.MaxY, ps.following)
	}

	for notch := 1; notch <= 2; notch++ {
		y0 := sc.Y
		m.tt.Wheel(700, 400, 0, -40) // a notch up, as the Mac sends one
		m.tt.Frame()                 // the frame the notch asks for, at once
		settle(30)                   // the glide's 150ms, and some
		if y0-sc.Y < 30 {
			t.Fatalf("notch %d up from %v moved the chat to %v (max %v), following %v", notch, y0, sc.Y, sc.MaxY, ps.following)
		}
	}
}
