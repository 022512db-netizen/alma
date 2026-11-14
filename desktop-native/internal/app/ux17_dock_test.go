package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// ⌘J / ⌘D / ⌘⇧J open the dock on their tab and close it from there;
// ⌘⌥B opens and closes it as it was.
func TestUx17DockKeys(t *testing.T) {
	a, _ := liveApp()
	tt := ui.NewTester(a.View, 1300, 800)
	frames := func() {
		for i := 0; i < 3; i++ {
			tt.Advance(16 * time.Millisecond)
			tt.Frame()
		}
	}
	frames()
	s := a.artS()
	step := func(mods ui.Modifiers, k ui.Key, open bool, tab, what string) {
		t.Helper()
		tt.Key(mods, k)
		frames()
		if s.open != open || (open && s.tab != tab) {
			t.Fatalf("%s: open %v tab %q", what, s.open, s.tab)
		}
	}
	step(ui.Cmd, ui.KeyJ, true, artTabTerminal, "⌘J")
	step(ui.Cmd, ui.KeyD, true, artTabDiff, "⌘D from Terminal")
	step(ui.Cmd, ui.KeyD, false, "", "⌘D on Changes")
	step(ui.Cmd|ui.Shift, ui.KeyJ, true, artTabPreview, "⌘⇧J")
	step(ui.Cmd|ui.Alt, ui.KeyB, false, "", "⌘⌥B")
	step(ui.Cmd|ui.Alt, ui.KeyB, true, artTabPreview, "⌘⌥B again")

	a.navigate("")
	frames()
	tt.Key(ui.Cmd, ui.KeyJ)
	frames()
	if s.open {
		t.Fatal("⌘J opened the dock on a new chat")
	}
}
