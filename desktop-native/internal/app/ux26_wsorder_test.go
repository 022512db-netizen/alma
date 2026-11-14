package app

import (
	"testing"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// The picker follows the sidebar's manual order; projects never placed
// keep their order after the placed ones.
func TestUx26WsOrdered(t *testing.T) {
	a := New()
	a.settingsTree = map[string]any{"ui": map[string]any{"projectSidebarOrder": []any{"c", "a"}}}
	l := []api.CmpWorkspace{{ID: "a"}, {ID: "b"}, {ID: "c"}, {ID: "d"}}
	got := ""
	for _, w := range a.ux26WsOrdered(l) {
		got += w.ID
	}
	if got != "cabd" {
		t.Fatalf("order %q, want cabd", got)
	}
	if l[0].ID != "a" {
		t.Fatal("the loaded list was reordered in place")
	}
}
