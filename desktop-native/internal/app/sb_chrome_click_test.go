package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// TestSbChromeClicks clicks the cluster right of the traffic lights —
// toggle, search, new chat — where a user does, under the macOS title-bar
// inset, at the default text size and at a larger one (content zoom ≠ 1):
// each must do what it says.
func TestSbChromeClicks(t *testing.T) {
	for _, fs := range []float64{uiSFontSizeDefault, 16} {
		a, _ := liveApp()
		a.settingsTree = map[string]any{"ui": map[string]any{"fontSize": fs}}
		tt := ui.NewTester(a.View, 1200, 800)
		tt.SetTitleBar(ui.TitleBar{Height: 39, Left: 78})
		settle := func() {
			for range 3 {
				tt.Advance(200 * time.Millisecond) // past the cluster's 300ms slide
				tt.Frame()
			}
		}
		settle()
		click := func(label string) {
			t.Helper()
			r, ok := tt.Find(label)
			if !ok {
				t.Fatalf("fontSize %v: no %q button", fs, label)
			}
			x, y := r.X+r.W/2, r.Y+r.H/2
			tt.Move(x, y)
			tt.Frame()
			tt.ClickAt(x, y)
			settle()
		}
		click("Collapse Sidebar")
		if a.sidebarShown {
			t.Fatalf("fontSize %v: the toggle did not close the sidebar", fs)
		}
		click("Expand Sidebar")
		if !a.sidebarShown {
			t.Fatalf("fontSize %v: the toggle did not open the sidebar", fs)
		}
		click("Search")
		if !a.pal.open {
			t.Fatalf("fontSize %v: Search did not open the palette", fs)
		}
		a.pal.open = false
		settle()
		click("New Chat")
		if a.current != "" {
			t.Fatalf("fontSize %v: New Chat left thread %q open", fs, a.current)
		}
	}
}
