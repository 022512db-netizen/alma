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

// A program that asked for the mouse (gitpane, a TUI's buttons) gets the
// clicks and drags as SGR reports; Shift still selects; a right-click
// opens Copy / Paste / "Send right-clicks to the program", and with that
// on the right button goes to the program too (Discord: tangcuyu).
func TestE2EHdtScreenMouse(t *testing.T) {
	t.Setenv("ALMA_NATIVE_PREFS", t.TempDir()+"/prefs.json")
	f := hdtLoadFixtures(t)
	f.Mouse = map[string]any{"tracking": "drag", "sgr": true}
	var mu sync.Mutex
	var texts []string
	srv := hdtFakeHost(t, f, func(method string, params map[string]any) {
		if method != "pane.send_text" {
			return
		}
		mu.Lock()
		defer mu.Unlock()
		texts = append(texts, params["text"].(string))
	})
	sent := func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), texts...)
	}
	has := func(prefix, end string) bool {
		return slices.ContainsFunc(sent(), func(s string) bool { return strings.Contains(s, prefix) && strings.HasSuffix(s, end) })
	}
	pane := &hdtPane{HostID: herdr.LocalHostID, HostName: "This Mac", ID: "p1", AgentStatus: "idle", Backend: &herdr.Backend{HostID: herdr.LocalHostID, Base: srv.URL}}
	a, p, tt := hdtE2E(t, 1014, 742, func(a *App, c *ui.Context, pal *theme.Palette) {
		ui.Column(c).Grow(1).FillHeight().Children(func() { a.hdtScreen(c, pal, pane) })
	})
	p.until(t, "the screen with the mouse", 10*time.Second, tt, func() bool {
		st := a.hdt().screens[pane.HostID+"|"+pane.ID]
		return st != nil && st.feed.State().Mouse != nil && st.appMouse != nil
	})
	st := a.hdt().screens[pane.HostID+"|"+pane.ID]
	a.hdt().rightToApp = false
	// On the screen's rows: a short screen sits at the view's bottom.
	y0 := st.top + 3.5*st.metrics.lh
	y1 := y0 + 2.5*st.metrics.lh
	// The read leaves the grid's blank last rows out; the grid, not the
	// text, ends at the view's bottom.
	if end := st.top + float32(st.mouseRows)*st.metrics.lh + hdtPadBottom; end < st.viewH-0.5 || end > st.viewH+0.5 {
		t.Errorf("the %d-row grid ends at %.1f, the view at %.1f (%d rows of text)", st.mouseRows, end, st.viewH, len(st.rows))
	}

	tt.Press(200, y0)
	tt.Move(260, y0)
	tt.Move(300, y1)
	tt.Release(300, y1)
	p.until(t, "press, drag and release reported", 5*time.Second, tt, func() bool {
		return has("\x1b[<0;", "M") && has("\x1b[<32;", "M") && has("\x1b[<0;", "m")
	})
	if !st.sel.empty() {
		t.Error("a click the program took selected text")
	}
	t.Logf("sent %q", sent())

	// Shift selects instead.
	n := len(sent())
	tt.ClickAtWith(ui.Shift, 200, y0)
	hdtSettle(p, tt, 300*time.Millisecond)
	if len(sent()) != n {
		t.Errorf("a Shift-click went to the program: %q", sent()[n:])
	}

	// A right-click opens the menu, with the opt-in.
	tt.RightClickAt(200, y0)
	hdtSettle(p, tt, 200*time.Millisecond)
	menu := tt.Menu()
	if !slices.Contains(menu, "Send right-clicks to the program") {
		t.Fatalf("menu %q", menu)
	}
	if err := tt.ChooseMenuItem("Send right-clicks to the program"); err != nil {
		t.Fatal(err)
	}
	hdtSettle(p, tt, 200*time.Millisecond)
	if !a.hdt().rightToApp {
		t.Fatal("the opt-in did not turn on")
	}
	var on bool
	if !artPrefGet(hdtPrefRight, &on) || !on {
		t.Error("the opt-in was not kept")
	}
	tt.CloseMenu()
	tt.RightClickAt(200, y0)
	p.until(t, "a right-click reported", 5*time.Second, tt, func() bool { return has("\x1b[<2;", "M") })
	if m := tt.Menu(); len(m) > 0 {
		t.Errorf("the menu opened with right-clicks going to the program: %q", m)
	}
}
