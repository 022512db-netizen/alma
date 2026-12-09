//go:build e2e

package app

import (
	"strings"
	"testing"
	"time"
)

// TestE2EBpBrowser shoots the browser panel's states: the default tab, a
// strip of URL tabs (one pinned, one in an environment), the tab menu,
// the environment dialog, the cookie popover and focus mode.
func TestE2EBpBrowser(t *testing.T) {
	for _, dark := range []bool{false, true} {
		t.Run(artScheme(dark), func(t *testing.T) {
			e := artE2ESetup(t, dark)
			a, tt := e.a, e.tt
			name := func(s string) string { return "bp-" + artScheme(dark) + "-" + s }
			e.wait(t, "dock ready", a.artReady)
			a.artSetTab(artTabPreview)
			a.artSetOpen(true)
			e.idle(1200 * time.Millisecond)
			shot(t, tt, name("b1-default"))

			s := a.artS()
			b := a.bpS()
			w := a.bpWorkspace(s.wsID)
			a.bpSaveEnvs([]bpEnv{{ID: "env-work", Name: "Work", Color: bpEnvColors[1]}})
			t1 := a.bpOpenURL(w, "https://example.com/", "user")
			t1.title = "Example Domain"
			t2 := a.bpOpenURL(w, "https://github.com/yetone/alma", "user")
			t2.title = "GitHub - alma"
			t2.envID = "env-work"
			t3 := a.bpOpenURL(w, "http://localhost:5173/", "agent")
			t3.title = "Vite App"
			t3.loading = true
			a.bpSetPinned(w, s.wsID, t1, true)
			w.active = t2.id
			e.idle(1200 * time.Millisecond)
			shot(t, tt, name("b2-tabs"))

			b.menu = &bpMenu{tabID: t2.id, x: 900, y: 120}
			e.idle(600 * time.Millisecond)
			shot(t, tt, name("b3-tabmenu"))
			b.menu = &bpMenu{tabID: t1.id, x: 760, y: 120, sub: true}
			e.idle(600 * time.Millisecond)
			shot(t, tt, name("b4-tabmenu-env"))
			b.menu = nil
			e.idle(600 * time.Millisecond)

			b.cookieOpen = true
			b.profLoaded = true
			e.idle(800 * time.Millisecond)
			shot(t, tt, name("b5-cookies"))
			// Clear browsing data (Discord: humorce): the row asks first,
			// naming the active tab's environment.
			if err := tt.Click("Clear browsing data…"); err != nil {
				t.Fatalf("%v; texts: %s", err, strings.Join(tt.Texts(), " | "))
			}
			e.idle(600 * time.Millisecond)
			if b.dataClr == nil || b.dataClr.ID != "env-work" || !tt.HasText("Clear browsing data of “Work”?") {
				t.Fatalf("clear data confirm: %+v; texts: %s", b.dataClr, strings.Join(tt.Texts(), " | "))
			}
			shot(t, tt, name("b5c-clear-data"))
			b.dataClr = nil
			e.idle(600 * time.Millisecond)
			if !b.cookieOpen {
				t.Fatal("closing the confirm closed the popover")
			}
			// A browser macOS won't let Alma read is a button to Full
			// Disk Access; one with nothing to import stays dimmed text.
			b.profMissing = []bpMissing{{"Google Chrome", bpUnreadable}, {"Google Chrome Beta", bpNoCookies}}
			opened := 0
			prevOpen := bpOpenDiskAccess
			bpOpenDiskAccess = func() { opened++ }
			e.idle(600 * time.Millisecond)
			shot(t, tt, name("b5b-cookies-unreadable"))
			if err := tt.Click("Google Chrome — Allow Full Disk Access to import"); err != nil {
				t.Fatalf("%v; texts: %s", err, strings.Join(tt.Texts(), " | "))
			}
			e.idle(300 * time.Millisecond)
			if opened != 1 {
				t.Fatalf("clicking the unreadable row opened Full Disk Access %d times, want 1", opened)
			}
			bpOpenDiskAccess = prevOpen
			b.profMissing = nil
			b.cookieOpen = false
			e.idle(600 * time.Millisecond)

			a.bpOpenEnvDialog(nil)
			e.idle(800 * time.Millisecond)
			shot(t, tt, name("b6-envdialog"))
			b.envDlg.open = false
			e.idle(800 * time.Millisecond)

			t3.loading = false
			// The dock tab bar's fill button, the one way to fill for every
			// tab (the browser's toolbar has no focus button of its own).
			if tt.HasText("Focus mode (full-width preview)") {
				t.Error("the browser toolbar still has its own focus button")
			}
			tt.Move(600, 300)
			e.idle(300 * time.Millisecond)
			shot(t, tt, name("b6b-fill-button"))
			if err := tt.Click(a.artFillLabel(false)); err != nil {
				t.Fatalf("%v; texts: %s", err, strings.Join(tt.Texts(), " | "))
			}
			if !a.bpFocusActive() {
				t.Fatal("the fill button did not fill")
			}
			tt.Move(600, 300)
			e.idle(1200 * time.Millisecond)
			shot(t, tt, name("b7-focus-pill"))
			// Click the pill, as a user would.
			if err := tt.Click("Type a message..."); err != nil {
				t.Fatal(err)
			}
			e.idle(1000 * time.Millisecond)
			if !b.fcExpanded {
				t.Fatal("clicking the pill did not expand the composer")
			}
			shot(t, tt, name("b8-focus-expanded"))
			b.fcExpanded, b.fcHidden = false, true
			tt.Frame()
			tt.Move(600, 300)
			e.idle(1000 * time.Millisecond)
			shot(t, tt, name("b9-focus-hidden"))
			tt.Move(640, 810)
			e.idle(1000 * time.Millisecond)
			shot(t, tt, name("b10-focus-tucked"))
			if err := tt.Click(a.artFillLabel(true)); err != nil {
				t.Fatalf("%v; texts: %s", err, strings.Join(tt.Texts(), " | "))
			}
			e.idle(1000 * time.Millisecond)
			if a.bpFocusActive() {
				t.Fatal("focus mode did not end")
			}
		})
	}
}
