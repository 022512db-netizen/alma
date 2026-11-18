package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// ⌘L in the Preview puts the caret in its address bar (T3Code's
// preview.focusUrl) while the focus is in the dock; elsewhere ⌘L is the
// composer's (focus_input_test.go). ⌘R with no page has nothing to reload.
func TestUx19PreviewKeys(t *testing.T) {
	a, _ := liveApp()
	tt := ui.NewTester(a.View, 1300, 800)
	frames := func() {
		for i := 0; i < 3; i++ {
			tt.Advance(100 * time.Millisecond)
			tt.Frame()
		}
	}
	frames()
	s := a.artS()
	s.wsID, s.threadID = "w1", a.current // a bound workspace
	tt.Key(ui.Cmd|ui.Shift, ui.KeyJ)
	frames()
	if !s.open || s.tab != artTabPreview {
		t.Fatalf("⌘⇧J: open %v tab %q", s.open, s.tab)
	}
	if a.bpS().addrFocused {
		t.Fatal("the address bar had the focus already")
	}
	for i := 0; i < 3 && !a.f6.inDock; i++ {
		tt.Key(0, ui.KeyF6)
		frames()
	}
	if !a.f6.inDock {
		t.Fatal("F6 did not reach the dock")
	}
	tt.Key(ui.Cmd, ui.KeyL)
	frames()
	if !a.bpS().addrFocused {
		t.Fatal("⌘L did not focus the address bar")
	}
	if a.bpReloadShown() {
		t.Fatal("reloaded a blank tab")
	}
}
