package app

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/theme"
)

// After T3Code #38458: a widget built again for a thread it was let go on
// keeps the height its page last reported while it loads, so what is
// under it stays where it was.
func TestGenUIWidgetOpensAtItsLastHeight(t *testing.T) {
	a, _ := liveApp()
	p := theme.Light()
	in := &bpgInput{html: "<div>chart</div>"}
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Children(func() {
			a.bpWidget(c, p, "k1", in, false)
			ui.Text(c, "below the widget")
		})
	}, 600, 2000)
	tt.Frame()
	r, ok := tt.Find("below the widget")
	if !ok {
		t.Fatalf("texts %q", tt.Texts())
	}
	if r.Y >= 300 {
		t.Fatalf("a widget never measured takes %v", r.Y)
	}
	a.bpg().heights["k1"] = 640
	tt.Frame()
	if r, _ = tt.Find("below the widget"); r.Y < 640 {
		t.Fatalf("a widget loading again starts at %v, not at its page's 640", r.Y)
	}
	// Shown: the page's own height, not held open.
	w := a.bpg().widgets["k1"]
	w.loaded, w.height = true, 200
	tt.Frame()
	if r, _ = tt.Find("below the widget"); r.Y >= 400 {
		t.Fatalf("a shown widget kept the old height: %v", r.Y)
	}
}
