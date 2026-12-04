//go:build e2e

package app

// The split over the window's own selection path: the page follows the
// route, hdcSelection reads the registry, and a split pane's selection
// comes from the host's snapshot (no stand-ins). A row's menu opens one
// beside; dragging a row out over the chat does too, as Alma's threads.

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestE2EHdcSplitRealSel(t *testing.T) {
	hdcE2ERealSel = true
	t.Cleanup(func() { hdcE2ERealSel = false })
	e := hdcE2ESetup(t, false)
	tt := e.tt
	e.until(t, "transcript", func() bool {
		return tt.HasText("Why does the sidebar flicker when a thread finishes streaming? Please find the cause and fix it.")
	})
	e.until(t, "sidebar", func() bool { _, ok := tt.Find("review"); return ok })
	if err := tt.RightClick("review"); err != nil {
		t.Fatal(err)
	}
	e.idle(300 * time.Millisecond)
	shot(t, tt, "hdc-split-real-menu")
	if _, ok := tt.Find("Open on the right"); !ok {
		t.Fatalf("no Open on the right in the row's menu; texts: %v", tt.Texts())
	}
	if err := tt.Click("Open on the right"); err != nil {
		t.Fatal(err)
	}
	e.until(t, "second chat", func() bool { return tt.HasText("Add a test for the reset broadcast.") })
	shot(t, tt, "hdc-split-real-right")
}

func TestE2EHdcSplitDrag(t *testing.T) {
	for _, dark := range []bool{false, true} {
		hdcSplitDragCase(t, dark)
	}
}

func hdcSplitDragCase(t *testing.T, dark bool) {
	hdcE2ERealSel = true
	t.Cleanup(func() { hdcE2ERealSel = false })
	e := hdcE2ESetup(t, dark)
	tt := e.tt
	mode := map[bool]string{false: "light", true: "dark"}[dark]
	first := "Why does the sidebar flicker when a thread finishes streaming? Please find the cause and fix it."
	second := "Add a test for the reset broadcast."
	e.until(t, "transcript", func() bool { return tt.HasText(first) })
	e.until(t, "sidebar", func() bool { _, ok := tt.Find("review"); return ok })
	rows0 := len(tt.FindAll("claude"))

	// Press the row and drag it out over the chat's right edge.
	r := hdcSplitRowTitle(tt, "review")
	x0, y0 := r.X+10, r.Y+r.H/2
	tt.Move(x0, y0)
	e.idle(50 * time.Millisecond)
	tt.Press(x0, y0)
	tx, ty := float32(1200), float32(430)
	const steps = 16
	for i := 1; i <= steps; i++ {
		f := float32(i) / steps
		tt.Move(x0+(tx-x0)*f, y0+(ty-y0)*f)
		e.idle(24 * time.Millisecond)
	}
	e.idle(400 * time.Millisecond)
	shot(t, tt, "hdc-split-drag-over-"+mode)
	if tt.HasText(second) {
		t.Fatal("the chat opened before the drop")
	}
	// The chip under the pointer names the chat dragged.
	if n := len(tt.FindAll("review")); n < 2 {
		t.Errorf("no chip under the pointer: %d \"review\" texts", n)
	}
	tt.Release(tx, ty)
	e.until(t, "chat dropped beside", func() bool { return tt.HasText(second) })
	tt.Move(640, 5)
	e.idle(900 * time.Millisecond)
	shot(t, tt, "hdc-split-drag-right-"+mode)
	left := e.find(t, first)
	right := e.find(t, second)
	if right.X <= left.X+left.W/2 {
		t.Fatalf("the dropped chat is not on the right: %v vs %v", left, right)
	}
	// The row names the chat beside it.
	if n := len(tt.FindAll("claude")); n <= rows0 {
		t.Errorf("no partner line: \"claude\" %d times, %d before", n, rows0)
	}

	// Hovered, the row offers Ungroup; it takes the chat out again.
	// The row's title, not the partner line under claude naming it.
	if r = hdcSplitRowTitle(tt, "review"); r.W == 0 {
		t.Fatal("no review row")
	}
	tt.Move(r.X+r.W/2, r.Y+r.H/2)
	e.idle(400 * time.Millisecond)
	shot(t, tt, "hdc-split-drag-ungroup-"+mode)
	u, ok := tt.Find("Ungroup split")
	if !ok {
		t.Fatalf("no Ungroup split on the row; texts: %v", tt.Texts())
	}
	tt.ClickAt(u.X+u.W/2, u.Y+u.H/2)
	e.idle(700 * time.Millisecond)
	if tt.HasText(second) {
		t.Fatal("Ungroup left the chat open")
	}
	if hdsActivePane(e.a.hdsSelected(), e.a.cvRoute()) != "p1" {
		t.Errorf("Ungroup opened the row")
	}

	// A short drag that stays in the sidebar splits nothing.
	r = hdcSplitRowTitle(tt, "review")
	x0, y0 = r.X+10, r.Y+r.H/2
	tt.Press(x0, y0)
	for i := 1; i <= 4; i++ {
		tt.Move(x0+float32(i*10), y0)
		e.idle(24 * time.Millisecond)
	}
	tt.Release(x0+40, y0)
	e.idle(500 * time.Millisecond)
	if tt.HasText(second) {
		t.Fatal("a drag within the sidebar opened a split")
	}
}

// hdcSplitRowTitle is a sidebar row's title: the tallest text of that name
// left of the chat (a partner line names it in smaller type).
func hdcSplitRowTitle(tt *ui.Tester, name string) ui.Rect {
	var r ui.Rect
	for _, f := range tt.FindAll(name) {
		if f.X < 266 && f.H > r.H {
			r = f
		}
	}
	return r
}
