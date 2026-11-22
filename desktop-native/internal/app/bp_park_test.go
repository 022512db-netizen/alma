package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// TestBpParkBoxTakesNoClick: a parked agent page takes no press over
// what it parks on, the viewport host around a page that emulates a
// phone's viewport included (X: @AngkinLv).
func TestBpParkBoxTakesNoClick(t *testing.T) {
	clicks := 0
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Box(c.Key("root")).Fill().Children(func() {
			row := ui.Box(c.Key("row")).Absolute().Left(0).Top(0).Size(400, 400)
			if row.Clicked() {
				clicks++
			}
			bpParkBox(c, "park", func() (float32, float32) { return 300, 300 }).Children(func() {
				// br_iab_viewport.go's viewport host.
				ui.Column(c.Key("park-vp")).AlignItems(ui.Center).Clip().Fill()
			})
		})
	}, 800, 600)
	tt.Frame()
	tt.ClickAt(100, 100)
	tt.Frame()
	if clicks != 1 {
		t.Fatalf("a click under the parked page: %d clicks on what it covers, want 1", clicks)
	}
}
