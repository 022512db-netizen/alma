package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// TestSidebarEdgeCursorIsColumnResize: the sidebar's edge shows the same
// column-resize cursor as the side panels' edges (after T3Code #33083).
func TestSidebarEdgeCursorIsColumnResize(t *testing.T) {
	a, _ := liveApp()
	a.sidebarShown = true
	tt := ui.NewTester(a.View, 1200, 800)
	tt.Frame()
	found := false
	for x := a.sb.width - 12; x <= a.sb.width+12; x += 0.5 {
		tt.Move(x, 400)
		tt.Frame()
		switch tt.Cursor() {
		case ui.CursorResizeColumn:
			found = true
		case ui.CursorResizeEW:
			t.Fatalf("sidebar edge at x=%v shows the east-west cursor", x)
		}
	}
	if !found {
		t.Fatalf("no column-resize cursor near the sidebar edge (width %v)", a.sb.width)
	}
}
