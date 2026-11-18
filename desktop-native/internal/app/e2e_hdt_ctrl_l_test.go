//go:build e2e

package app

import (
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/herdr"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// Ctrl+L in a focused herdr screen clears the shell's screen: the window's
// Ctrl+L (Focus Input on Windows and Linux, ux15_keys.go) does not take it.
func TestE2EHdtScreenCtrlL(t *testing.T) {
	f := hdtLoadFixtures(t)
	var mu sync.Mutex
	var keys []string
	srv := hdtFakeHost(t, f, func(method string, params map[string]any) {
		if method != "pane.send_keys" {
			return
		}
		mu.Lock()
		defer mu.Unlock()
		for _, k := range params["keys"].([]any) {
			keys = append(keys, k.(string))
		}
	})
	sent := func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), keys...)
	}
	pane := &hdtPane{HostID: herdr.LocalHostID, HostName: "This Mac", ID: "p1", AgentStatus: "idle", Backend: &herdr.Backend{HostID: herdr.LocalHostID, Base: srv.URL}}
	windowL := 0
	a, p, tt := hdtE2E(t, 1014, 742, func(a *App, c *ui.Context, pal *theme.Palette) {
		if c.Shortcut(ui.Ctrl, ui.KeyL) { // as Focus Input off macOS
			windowL++
		}
		ui.Column(c).Grow(1).FillHeight().Children(func() { a.hdtScreen(c, pal, pane) })
	})
	p.until(t, "the screen", 10*time.Second, tt, func() bool {
		st := a.hdt().screens[pane.HostID+"|"+pane.ID]
		return st != nil && strings.Contains(st.feed.State().Text, "README.md")
	})
	st := a.hdt().screens[pane.HostID+"|"+pane.ID]
	tt.ClickAt(100, 652)
	hdtSettle(p, tt, 300*time.Millisecond)
	if !st.focused {
		t.Fatal("a click did not focus the terminal")
	}
	tt.Key(ui.Ctrl, ui.KeyL)
	p.until(t, "ctrl+l sent", 5*time.Second, tt, func() bool {
		return slices.ContainsFunc(sent(), func(k string) bool { return strings.Contains(strings.ToLower(k), "l") })
	})
	if windowL != 0 {
		t.Errorf("the window took the terminal's Ctrl+L (%d)", windowL)
	}
	t.Logf("sent %v", sent())
}
