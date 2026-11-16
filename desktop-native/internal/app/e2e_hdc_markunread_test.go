//go:build e2e

package app

// A finished agent's row offers Mark as Unread, as Alma's own threads do;
// the open one, read while it is open, does not.

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestE2EHdsMarkUnread(t *testing.T) {
	for _, dark := range []bool{false, true} {
		hdsMarkUnreadCase(t, dark)
	}
}

func hdsMarkUnreadCase(t *testing.T, dark bool) {
	hdcE2EFixture = func(fx *hdcFixture) {
		for i := range fx.Snapshot.Panes {
			if fx.Snapshot.Panes[i].PaneID == "p2" {
				fx.Snapshot.Panes[i].Status = "done"
			}
		}
	}
	// review's tab and pane: idle → done
	hdcE2ESnapshot = func(s string) string { return strings.ReplaceAll(s, `"idle"`, `"done"`) }
	t.Cleanup(func() { hdcE2EFixture, hdcE2ESnapshot = nil, nil })
	e := hdcE2ESetup(t, dark)
	tt := e.tt
	tt.Frame()
	e.until(t, "sidebar", func() bool { _, ok := tt.Find("review"); return ok })
	if err := tt.RightClick("review"); err != nil {
		t.Fatal(err)
	}
	e.idle(300 * 1e6)
	if _, ok := tt.Find("Mark as Unread"); !ok {
		t.Fatalf("no Mark as Unread on a finished agent; texts: %v", tt.Texts())
	}
	mode := map[bool]string{false: "light", true: "dark"}[dark]
	shot(t, tt, "hds-markunread-menu-"+mode)
	if err := tt.Click("Mark as Unread"); err != nil {
		t.Fatal(err)
	}
	e.idle(300 * 1e6)
	shot(t, tt, "hds-markunread-after-"+mode)
	if err := tt.RightClick("review"); err != nil {
		t.Fatal(err)
	}
	e.idle(300 * 1e6)
	if _, ok := tt.Find("Mark as Read"); !ok {
		t.Fatalf("marked unread, but the menu offers no Mark as Read; texts: %v", tt.Texts())
	}
	tt.Click("Mark as Read")
	e.idle(300 * 1e6)
	tt.RightClick("review")
	e.idle(300 * 1e6)
	if _, ok := tt.Find("Mark as Unread"); !ok {
		t.Fatalf("marked read, but no Mark as Unread; texts: %v", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	e.idle(300 * 1e6)
	if err := tt.RightClick("claude"); err == nil {
		e.idle(300 * 1e6)
		if _, ok := tt.Find("Mark as Unread"); ok {
			t.Fatal("Mark as Unread on an agent still working")
		}
	}
}
