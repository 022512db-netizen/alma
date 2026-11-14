package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// ⌘⌥A lists this mode's themes, the saved one chosen; ↓ tries the next on
// the window, Escape puts the saved one back, Enter keeps what was tried.
func TestUx19ThemePicker(t *testing.T) {
	a, _ := liveApp()
	a.themeSetting = "dark"
	a.settingsTree = map[string]any{"general": map[string]any{"theme": "dark"}}
	tt := ui.NewTester(a.View, 1300, 800)
	frames := func() {
		for i := 0; i < 3; i++ {
			tt.Advance(100 * time.Millisecond)
			tt.Frame()
		}
	}
	frames()
	tt.Key(ui.Cmd|ui.Alt, ui.KeyA)
	frames()
	if !a.th.open || !a.th.dark || a.th.sel != 0 {
		t.Fatalf("⌘⌥A: open %v dark %v sel %d", a.th.open, a.th.dark, a.th.sel)
	}
	items := a.ux19ThemeItems("")
	if len(items) < 3 || items[0].name != "" {
		t.Fatalf("items %d, first %q", len(items), items[0].name)
	}
	tt.Key(0, ui.KeyDown)
	frames()
	if d := a.tcStore(); d.preview == nil || *d.preview != items[1].name {
		t.Fatalf("↓ did not try %q", items[1].name)
	}
	tt.Key(0, ui.KeyEscape)
	frames()
	if a.th.open || a.tcStore().preview != nil || a.tcConfig() != nil {
		t.Fatalf("Escape: open %v preview %v cfg %v", a.th.open, a.tcStore().preview, a.tcConfig())
	}

	tt.Key(ui.Cmd|ui.Alt, ui.KeyA)
	frames()
	tt.Type(items[2].label)
	frames()
	if got := a.ux19ThemeItems(a.th.query); len(got) == 0 || got[0].name != items[2].name {
		t.Fatalf("filter %q: %+v", a.th.query, got)
	}
	tt.Key(0, ui.KeyEnter)
	frames()
	if a.th.open || a.tcStore().preview != nil || a.ux19CurrentTheme(true) != items[2].name {
		t.Fatalf("Enter: open %v saved %q", a.th.open, a.ux19CurrentTheme(true))
	}
	if _, ok := tt.Find(items[2].label); ok {
		t.Fatal("the picker still shows")
	}

	// It opens on the saved theme; ⌘⌥A closes it again.
	tt.Key(ui.Cmd|ui.Alt, ui.KeyA)
	frames()
	if !a.th.open || a.ux19ThemeItems("")[a.th.sel].name != items[2].name {
		t.Fatalf("reopened on %d", a.th.sel)
	}
	tt.Key(ui.Cmd|ui.Alt, ui.KeyA)
	frames()
	if a.th.open {
		t.Fatal("⌘⌥A did not close it")
	}

	// The palette lists it too.
	a.openPalette()
	frames()
	tt.Type("choose theme")
	frames()
	tt.Key(0, ui.KeyEnter)
	frames()
	if a.pal.open || !a.th.open {
		t.Fatalf("palette: open %v, picker %v", a.pal.open, a.th.open)
	}
}
