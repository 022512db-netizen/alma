package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/theme"
)

// TestUx21NumSettle: a number typed into a settings field applies once
// typing pauses, or at Enter, never the digits on the way to it.
func TestUx21NumSettle(t *testing.T) {
	p := theme.Light()
	var d g3NumDraft
	val, saves := 7.0, 0
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Padding(20, 20).Background(p.Background).Grow(1).Children(func() {
			if v, ok := g3NumberInputStyled(c.Key("n"), p, &d, val, 1, 365, false, false, func(e ui.Element) { e.Width(160) }); ok {
				val = v
				saves++
			}
		})
	}, 360, 200)
	settle := func(n int) {
		for range n {
			tt.Advance(30 * time.Millisecond)
			tt.Frame()
		}
	}
	settle(4)
	tt.ClickAt(34, 36)
	settle(2)
	tt.Key(0, ui.KeyEnd)
	tt.Key(0, ui.KeyBackspace)
	tt.Type("3")
	settle(3)
	tt.Type("0")
	settle(3)
	if saves != 0 {
		t.Fatalf("saved %v while typing (%d saves)", val, saves)
	}
	settle(25) // past g3NumSettle
	if val != 30 || saves != 1 {
		t.Fatalf("after the pause: %v in %d saves, want 30 in 1", val, saves)
	}
	tt.Key(0, ui.KeyBackspace)
	tt.Type("5")
	tt.Key(0, ui.KeyEnter)
	settle(2)
	if val != 35 || saves != 2 {
		t.Fatalf("Enter: %v in %d saves, want 35 in 2", val, saves)
	}
	settle(30)
	if saves != 2 {
		t.Fatalf("saved again after Enter: %d saves", saves)
	}
	tt.Key(0, ui.KeyUp)
	settle(1)
	if val != 36 {
		t.Fatalf("ArrowUp: %v, want 36 at once", val)
	}
}
