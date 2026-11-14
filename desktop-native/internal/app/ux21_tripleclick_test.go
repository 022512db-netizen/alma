package app

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

// A triple click on a line with a link in it selects the whole line, the
// link and the text on both sides (T3Code #32334).
func TestUx21TripleClickLink(t *testing.T) {
	a, ts := liveApp()
	a.defaultModel = "p:m"
	ts.data.Messages = append(ts.data.Messages,
		mustMsg("u1", "user", "hi", 0),
		mustMsg("a1", "assistant", "Read the [setup guide](https://example.com/setup) before you start the server.", 1))
	tt := ui.NewTester(a.View, 1200, 800)
	for i := 0; i < 3; i++ {
		tt.Frame()
	}
	pr, ok1 := tt.Find("Read the \ufffcsetup guide before you start the server.")
	lr, ok2 := tt.Find("\ufffcsetup guide")
	if !ok1 || !ok2 {
		t.Fatalf("texts: %q", tt.Texts())
	}
	y := lr.Y + lr.H/2
	for _, pt := range [][2]float32{{pr.X + 4, y}, {lr.X + lr.W/2, y}, {lr.X + lr.W + 30, y}} {
		x, y := pt[0], pt[1]
		at := x
		for i := 0; i < 3; i++ {
			tt.ClickAt(x, y)
		}
		tt.Frame()
		tt.Key(ui.Cmd, ui.KeyC)
		tt.Frame()
		got := strings.TrimSpace(tt.Clipboard())
		if got != "Read the setup guide before you start the server." {
			t.Errorf("triple click at x %v copied %q", at, got)
		}
	}
}
