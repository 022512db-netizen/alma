package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// TestZ4ParkSize: 1024x768 until the browser panel has drawn a page, then
// the panel's last page size, kept while the panel is hidden.
func TestZ4ParkSize(t *testing.T) {
	a := New()
	if w, h := a.z4ParkSize(); w != 1024 || h != 768 {
		t.Fatalf("before the panel: %vx%v", w, h)
	}
	z := a.bzS()
	z.page, z.pageTab = ui.Rect{X: 300, Y: 40, W: 900, H: 700}, "z4-tab"
	if w, h := a.z4ParkSize(); w != 900 || h != 700 {
		t.Fatalf("panel page: %vx%v", w, h)
	}
	z.page = ui.Rect{}
	if w, h := a.z4ParkSize(); w != 900 || h != 700 {
		t.Fatalf("panel hidden: %vx%v", w, h)
	}
}
