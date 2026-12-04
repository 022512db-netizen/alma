//go:build e2e

package app

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/herdr"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// A mouse wheel's notches (not precise: 40 DIPs on macOS)
// scroll a herdr terminal as a touchpad does (Discord: INNOKSADK).
func TestE2EHdtMouseWheel(t *testing.T) {
	f := hdtLoadFixtures(t)
	srv := hdtFakeHost(t, f)
	pane := &hdtPane{HostID: herdr.LocalHostID, HostName: "This Mac", ID: "p1", AgentStatus: "idle", Backend: &herdr.Backend{HostID: herdr.LocalHostID, Base: srv.URL}}
	a, p, tt := hdtE2E(t, 1014, 742, func(a *App, c *ui.Context, pal *theme.Palette) {
		ui.Column(c).Grow(1).FillHeight().Children(func() { a.hdtScreen(c, pal, pane) })
	})
	p.until(t, "the screen", 10*time.Second, tt, func() bool {
		st := a.hdt().screens[pane.HostID+"|"+pane.ID]
		return st != nil && strings.Contains(st.feed.State().Text, "README.md")
	})
	tt.Move(300, 200)
	hdtSettle(p, tt, 300*time.Millisecond)
	st := a.hdt().screens[pane.HostID+"|"+pane.ID]
	t.Logf("before: scrollY=%v maxY=%v history=%v", st.scrollY, st.maxY, st.history != nil)
	for i := 0; i < 8; i++ {
		tt.Wheel(300, 200, 0, -40)
		hdtSettle(p, tt, 200*time.Millisecond)
		t.Logf("notch %d: scrollY=%v maxY=%v history=%v", i, st.scrollY, st.maxY, st.history != nil)
	}
	if st.history == nil {
		t.Fatalf("the wheel did not reach the scrollback")
	}
	y := st.scrollY
	tt.Wheel(300, 200, 0, 40)
	hdtSettle(p, tt, 200*time.Millisecond)
	t.Logf("down: scrollY %v -> %v", y, st.scrollY)
	if st.scrollY <= y {
		t.Errorf("a notch down did not scroll: %v -> %v", y, st.scrollY)
	}
}
