//go:build e2e

package app

// Herdr chats split as Alma's threads do: a row's menu opens it beside the
// chat on screen, both transcripts show, a divider splits them, and the
// pane's close takes it out again.

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestE2EHdcSplit(t *testing.T) {
	for _, dark := range []bool{false, true} {
		hdcSplitCase(t, dark)
	}
}

func hdcSplitCase(t *testing.T, dark bool) {
	fx := hdcLoadFixture(t)
	sels := map[string]*hdcSel{}
	hdcSplitTestSel = func(a *App, hostID, paneID string) *hdcSel {
		s := sels[paneID]
		if s == nil {
			base := hdcTestSelect(a)
			s = &hdcSel{HostID: hostID, HostName: base.HostName, Backend: base.Backend, Pane: fx.pane(paneID)}
			sels[paneID] = s
		}
		return s
	}
	t.Cleanup(func() { hdcSplitTestSel = nil })
	e := hdcE2ESetup(t, dark)
	tt := e.tt
	mode := map[bool]string{false: "light", true: "dark"}[dark]
	e.until(t, "transcript", func() bool {
		return tt.HasText("Why does the sidebar flicker when a thread finishes streaming? Please find the cause and fix it.")
	})
	e.until(t, "sidebar", func() bool { _, ok := tt.Find("review"); return ok })

	if err := tt.RightClick("review"); err != nil {
		t.Fatal(err)
	}
	e.idle(300 * time.Millisecond)
	if _, ok := tt.Find("Open on the right"); !ok {
		t.Fatalf("no Open on the right in the row's menu; texts: %v", tt.Texts())
	}
	shot(t, tt, "hdc-split-menu-"+mode)
	if err := tt.Click("Open on the right"); err != nil {
		t.Fatal(err)
	}
	e.until(t, "second chat", func() bool { return tt.HasText("Add a test for the reset broadcast.") })
	tt.Move(640, 5)
	e.idle(900 * time.Millisecond)
	shot(t, tt, "hdc-split-right-"+mode)
	left := e.find(t, "Why does the sidebar flicker when a thread finishes streaming? Please find the cause and fix it.")
	right := e.find(t, "Add a test for the reset broadcast.")
	if right.X <= left.X+left.W/2 || right.X < 266+300 {
		t.Fatalf("the second chat is not right of the first: %v vs %v", left, right)
	}
	if _, ok := tt.Find("Close split"); !ok { // the pane's close, an icon with that label
		t.Fatalf("no close on the second pane")
	}

	// The row of a chat already beside offers Close split instead.
	if err := tt.RightClick("review"); err != nil {
		t.Fatal(err)
	}
	e.idle(300 * time.Millisecond)
	if _, ok := tt.Find("Open on the right"); ok {
		t.Fatal("Open on the right for a chat already in the split")
	}
	shot(t, tt, "hdc-split-menu-open-"+mode)
	if err := tt.Click("Close split"); err != nil {
		t.Fatalf("no Close split in the menu: %v; texts: %v", err, tt.Texts())
	}
	e.idle(600 * time.Millisecond)
	if tt.HasText("Add a test for the reset broadcast.") {
		t.Fatal("the second chat stayed after Close split")
	}

	// Below, then the pane's own close.
	tt.RightClick("review")
	e.idle(300 * time.Millisecond)
	if err := tt.Click("Open below"); err != nil {
		t.Fatal(err)
	}
	e.until(t, "chat below", func() bool { return tt.HasText("Add a test for the reset broadcast.") })
	tt.Move(640, 5)
	e.idle(900 * time.Millisecond)
	shot(t, tt, "hdc-split-below-"+mode)
	below := e.find(t, "Add a test for the reset broadcast.")
	if below.Y < 820/2-40 {
		t.Fatalf("the second chat is not below: %v", below)
	}
	r, ok := tt.Find("Close split")
	if !ok {
		t.Fatalf("no close on the pane below")
	}
	tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
	e.idle(600 * time.Millisecond)
	if tt.HasText("Add a test for the reset broadcast.") {
		t.Fatal("the pane's close left it open")
	}
	tt.Key(0, ui.KeyEscape)
}
