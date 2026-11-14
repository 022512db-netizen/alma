package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// F6 steps the focus from the composer to the dock, round to the open
// thread's row in the sidebar and back to the composer; ⇧F6 goes back.
func TestUx19FocusRegions(t *testing.T) {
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
	if got := a.ux19Regions(); len(got) != 2 {
		t.Fatalf("regions with the dock closed: %v", got)
	}
	s := a.artS()
	s.wsID, s.threadID = "w1", a.current
	tt.Key(ui.Cmd|ui.Shift, ui.KeyJ) // the dock, on Preview
	frames()
	if !s.open {
		t.Fatal("no dock")
	}
	tt.Key(0, ui.KeyF6) // the focus is nowhere in particular: the composer's turn is next
	frames()
	if !a.f6.inCmp && !a.f6.inDock {
		t.Fatalf("F6 from nowhere: side %v dock %v", a.f6.inSide, a.f6.inDock)
	}
	if !a.f6.inCmp {
		tt.Key(ui.Shift, ui.KeyF6)
		frames()
	}
	if !a.f6.inCmp {
		t.Fatal("not in the composer")
	}
	tt.Key(0, ui.KeyF6)
	frames()
	if !a.f6.inDock || a.f6.inSide {
		t.Fatalf("F6 → dock: side %v dock %v", a.f6.inSide, a.f6.inDock)
	}
	tt.Key(0, ui.KeyF6)
	frames()
	if !a.f6.inSide || a.f6.inDock {
		t.Fatalf("F6 → sidebar: side %v dock %v", a.f6.inSide, a.f6.inDock)
	}
	if !tt.Focused(sbTitle(a.threadByID(a.current))) {
		t.Fatal("the open thread's row hasn't the focus")
	}
	tt.Key(0, ui.KeyF6)
	frames()
	if !a.f6.inCmp {
		t.Fatal("F6 → composer")
	}
	tt.Key(ui.Shift, ui.KeyF6)
	frames()
	if !a.f6.inSide {
		t.Fatal("⇧F6 → sidebar")
	}
}
