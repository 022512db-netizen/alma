package app

import (
	"image/png"
	"os"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// starryard: on Windows the side panel's × sat flush against the
// window's minimize, in the same row, and a click meant for the panel
// closed the window. The panel's close now keeps a divider's room from
// the window's controls.
func TestDockCloseApartFromWindowControls(t *testing.T) {
	gwmGOOS = "windows"
	defer func() { gwmGOOS = "darwin" }()
	if gwmHideWindowControls() {
		t.Skip("window controls hidden here (ALMA_WINDOW_CONTROLS)")
	}
	a, _ := liveApp()
	tt := ui.NewTester(a.View, 1400, 800)
	a.artSetOpen(true)
	tt.Advance(600 * time.Millisecond)
	tt.Frame()
	if dir := os.Getenv("ALMA_E2E_SHOTS"); dir != "" {
		if f, err := os.Create(dir + "/dock-win-controls.png"); err == nil {
			_ = png.Encode(f, tt.Image())
			f.Close()
		}
	}
	minR, ok := tt.Find("Minimize")
	if !ok {
		t.Fatal("no window controls drawn")
	}
	var dock ui.Rect
	found := false
	for _, r := range tt.FindAll("Close") {
		if r.Y < 40 && r.X+r.W <= minR.X && r.X > dock.X {
			dock, found = r, true
		}
	}
	if !found {
		t.Fatal("no side panel close left of the window controls")
	}
	if gap := minR.X - (dock.X + dock.W); gap < 12 {
		t.Fatalf("panel close %.1fpx from minimize, want a divider's room", gap)
	}
}
