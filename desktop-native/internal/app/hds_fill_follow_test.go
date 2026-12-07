package app

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/yetone/alma/desktop-native/internal/herdr"
)

// With the dock filling the window the herdr page is not drawn, and it
// was the page that pointed the selection at the route's pane: a chat
// picked in the sidebar changed the route while the dock's terminal (and
// the floating composer) stayed on the chat before (Discord: xsw).
func TestHdsFillFollowsSidebarPick(t *testing.T) {
	t.Setenv("ALMA_NATIVE_PREFS", filepath.Join(t.TempDir(), "ui-prefs.json"))
	a := New()
	t.Cleanup(a.Close)
	a.settingsTree = map[string]any{}
	reg := herdr.NewRegistry("http://127.0.0.1:1", nil, nil)
	reg.Refresh()
	t.Cleanup(reg.Close)
	a.hds.reg, a.hds.watched = reg, map[string]bool{}
	pick := func(id string) {
		a.hds.fresh, a.hds.freshHost, a.hds.freshUntil = herdr.Pane{ID: id, Cwd: "/tmp/" + id}, herdr.LocalHostID, time.Now().Add(time.Minute)
		a.navigate(herdr.PaneRoute(herdr.LocalHostID, id))
	}
	pick("p1")
	a.hdsFollowRoute() // what the page does as it draws
	if a.hds.shownPane != "p1" {
		t.Fatalf("shownPane = %q, want p1", a.hds.shownPane)
	}
	pick("p2")
	if !a.artHdMode() {
		t.Fatal("not on the herdr page")
	}
	a.hdcFillFrame() // the frame of a filled dock, the page undrawn
	if a.hds.shownPane != "p2" {
		t.Fatalf("filled: shownPane = %q, want p2", a.hds.shownPane)
	}
	if sel := a.hdcSelection(); sel == nil || sel.Pane.ID != "p2" {
		t.Fatalf("filled: selection %+v, want p2", sel)
	}
}
