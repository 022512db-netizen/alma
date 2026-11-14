package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/api"
)

// One Ctrl+Tab is one step: the sidebar and the keybindings table both
// register it, and only the first claim may act, or a press skips a thread.
func TestUx8CtrlTabOneStep(t *testing.T) {
	a := New()
	defer a.Close()
	a.threadsReady = true
	a.threads = []api.Thread{{ID: "a", Title: "A", CreatedAt: "2026-01-03T00:00:00Z"}, {ID: "b", Title: "B", CreatedAt: "2026-01-02T00:00:00Z"}, {ID: "c", Title: "C", CreatedAt: "2026-01-01T00:00:00Z"}}
	tt := ui.NewTester(a.View, 1280, 820)
	tt.Frame()
	a.navigate("a")
	tt.Frame()
	tt.Key(ui.Ctrl, ui.KeyTab)
	tt.Frame()
	if a.current != "b" {
		t.Fatalf("Ctrl+Tab from a opened %q, want b", a.current)
	}
	tt.Key(ui.Ctrl|ui.Shift, ui.KeyTab)
	tt.Frame()
	if a.current != "a" {
		t.Fatalf("Ctrl+Shift+Tab from b opened %q, want a", a.current)
	}
}
