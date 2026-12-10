package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// TestUx3Jump: ⌘2 opens the sidebar's second thread, and holding ⌘ shows
// the numbers.
func TestUx3Jump(t *testing.T) {
	a, _ := liveApp()
	now := time.Now().UTC().Format(time.RFC3339)
	a.threads = append(a.threads, api.Thread{ID: "j1", Title: "Alpha", UpdatedAt: now}, api.Thread{ID: "j2", Title: "Bravo", UpdatedAt: now})
	a.sbTouch()
	tt := ui.NewTester(a.View, 1200, 800)
	tt.Frame()
	tt.Frame()
	if len(a.ux3.order) < 2 {
		t.Fatalf("rows drawn: %v", a.ux3.order)
	}
	want := a.ux3.order[1].Thread
	tt.HoldModifiers(ui.Cmd)
	tt.Frame()
	if !tt.HasText(ux3Label(2)) {
		t.Fatalf("no %s badge while held: %v", ux3Label(2), tt.Texts())
	}
	tt.Key(ui.Cmd, ui.Key2)
	tt.Frame()
	if a.current != want {
		t.Fatalf("⌘2 opened %q, want %q", a.current, want)
	}
	tt.HoldModifiers(0)
	tt.Frame()
	if tt.HasText(ux3Label(2)) {
		t.Fatal("badge stayed after letting go")
	}
}
