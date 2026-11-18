package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// ⌘L (Ctrl+L on Windows and Linux) puts the caret in the composer from
// anywhere outside the in-app browser (Discord: Shawn).
func TestFocusInputShortcut(t *testing.T) {
	a, _ := liveApp()
	a.defaultModel = "p:m"
	a.sidebarShown = true
	tt := ui.NewTester(a.View, 1300, 800)
	frames := func() {
		for i := 0; i < 3; i++ {
			tt.Advance(100 * time.Millisecond)
			tt.Frame()
		}
	}
	frames()
	tt.Key(0, ui.KeyF6)
	frames()
	if !a.f6.inCmp {
		tt.Key(0, ui.KeyF6)
		frames()
	}
	tt.Key(0, ui.KeyF6) // on to the sidebar's row
	frames()
	if a.f6.inCmp {
		t.Fatal("the composer kept the focus")
	}
	tt.Key(ui.Cmd, ui.KeyL)
	frames()
	if !a.f6.inCmp {
		t.Fatalf("⌘L left the focus out of the composer (side %v dock %v)", a.f6.inSide, a.f6.inDock)
	}
	// With the Preview open, ⌘L from outside the dock is still the
	// composer's; from in the dock it is the address bar's (ux19).
	s := a.artS()
	s.wsID, s.threadID = "w1", a.current
	tt.Key(ui.Cmd|ui.Shift, ui.KeyJ)
	frames()
	tt.Key(ui.Cmd, ui.KeyL)
	frames()
	if !a.f6.inCmp || a.bpS().addrFocused {
		t.Fatalf("⌘L with the Preview open: composer %v, address bar %v", a.f6.inCmp, a.bpS().addrFocused)
	}
	if v, ok := a.palBinding("focusInput"); !ok || v == "" {
		t.Fatal("no Focus Input binding")
	}
}
