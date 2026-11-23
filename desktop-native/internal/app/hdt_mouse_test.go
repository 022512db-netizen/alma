package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/herdr"
)

func TestHdtMouseCell(t *testing.T) {
	st := &hdtScreenState{cellW: 8, metrics: hdtMetrics{lh: 16}, mouseCols: 80, mouseRows: 24}
	col, row, ok := st.mouseCell(hdtPadX+8*11+1, hdtPadTop+16*2+1)
	if !ok || col != 12 || row != 3 {
		t.Fatalf("cell %d,%d %v", col, row, ok)
	}
	if col, row, _ := st.mouseCell(hdtPadX+8*500, hdtPadTop+16*500); col != 80 || row != 24 {
		t.Fatalf("clamped %d,%d", col, row)
	}
	if _, _, ok := st.mouseCell(0, 0); ok && hdtPadX > 0 {
		t.Fatal("left of the screen is no cell")
	}
}

func TestHdtMouseTakes(t *testing.T) {
	st := &hdtScreenState{}
	if st.takesMouse(0) {
		t.Fatal("no mouse asked for")
	}
	st.appMouse = &herdr.TerminalMouse{Tracking: "drag", SGR: true}
	if !st.takesMouse(0) || st.takesMouse(ui.Shift) || st.takesMouse(ui.Alt) {
		t.Fatal("Shift and Option select instead")
	}
	if hdtMouseButton(0) != 0 || hdtMouseButton(1) != 2 || hdtMouseButton(2) != 1 {
		t.Fatal("buttons")
	}
}
