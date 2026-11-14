package app

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// Bindings read as each platform writes them; the palette shows them.
func TestUx20KeyLabel(t *testing.T) {
	for _, tc := range []struct{ goos, v, want string }{
		{"darwin", "Cmd+Shift+M", "⇧⌘M"},
		{"darwin", "Cmd+Alt+Shift+A", "⌥⇧⌘A"},
		{"darwin", "Ctrl+Tab", "⌃⇥"},
		{"darwin", "Cmd+Shift+Space", "⇧⌘Space"},
		{"darwin", "Cmd+,", "⌘,"},
		{"darwin", "Cmd+PageUp", "⌘⇞"},
		{"darwin", "Alt+ArrowUp", "⌥↑"},
		{"windows", "Ctrl+Shift+M", "Ctrl+Shift+M"},
		{"windows", "Cmd+K", "Win+K"},
		{"linux", "Alt+ArrowUp", "Alt+↑"},
		{"linux", "Ctrl+Escape", "Ctrl+Esc"},
		{"windows", "Ctrl+PageDown", "Ctrl+PgDn"},
		{"linux", "Alt+PageUp", "Alt+PgUp"},
		{"linux", "nonsense", "nonsense"},
	} {
		if got := kbLabelFor(tc.goos, tc.v); got != tc.want {
			t.Errorf("%s %q: %q, want %q", tc.goos, tc.v, got, tc.want)
		}
	}

	a, _ := liveApp()
	tt := ui.NewTester(a.View, 1300, 800)
	frames := func() {
		for i := 0; i < 3; i++ {
			tt.Advance(100 * time.Millisecond)
			tt.Frame()
		}
	}
	frames()
	a.openPalette()
	frames()
	tt.Type("choose theme")
	frames()
	v, _ := a.palBinding("themePicker")
	if !tt.HasText(kbLabel(v)) {
		t.Fatalf("no keycap %q in the palette: %s", kbLabel(v), strings.Join(tt.Texts(), " | "))
	}
}
