package app

import (
	"bytes"
	"image/png"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// A changed digit rolls: part way it is neither the old frame nor the new
// one, and it settles on exactly what a fresh draw of the new text gives.
func TestMgRollRollsThenSettles(t *testing.T) {
	text := "9s"
	draw := func() *ui.Tester {
		return ui.NewTester(func(c *ui.Context) {
			ui.Box(c).Size(80, 30).Background(ui.Hex("#ffffff")).Padding(4).Children(func() {
				mgRoll(c, "n", text, 14, 1.4, ui.Hex("#1c1c21"))
			})
		}, 80, 30)
	}
	shot := func(tt *ui.Tester) []byte {
		var b bytes.Buffer
		_ = png.Encode(&b, tt.Image())
		return b.Bytes()
	}
	step := func(tt *ui.Tester, n int) {
		for i := 0; i < n; i++ {
			tt.Advance(16 * time.Millisecond)
			tt.Frame()
		}
	}
	tt := draw()
	step(tt, 2)
	before := shot(tt)
	text = "10s"
	step(tt, 4) // ~64ms of 260
	mid := shot(tt)
	step(tt, 30)
	after := shot(tt)
	fresh := draw()
	step(fresh, 2)
	if !bytes.Equal(after, shot(fresh)) {
		t.Fatal("after the roll the number is not what a fresh draw of it shows")
	}
	if bytes.Equal(mid, before) || bytes.Equal(mid, after) {
		t.Fatal("part way the number is the old or the new one: it jumped instead of rolling")
	}
}

// While it rolls, the number asks for the endless animations' frames (30
// a second, 10 behind another app), not one a refresh of a 120 Hz display:
// its clock ticks for as long as an agent works, and each frame rebuilds
// the whole window.
func TestMgRollFramesOnLoopGrid(t *testing.T) {
	for _, focused := range []bool{true, false} {
		text := "9s"
		built := 0
		tt := ui.NewTester(func(c *ui.Context) {
			built++
			ui.Box(c).Size(80, 30).Children(func() { mgRoll(c, "n", text, 14, 1.4, ui.Hex("#1c1c21")) })
		}, 80, 30)
		tt.SetRefreshRate(120)
		tt.SetFocused(focused)
		tt.Frame()
		text = "10s"
		tt.Frame()
		built = 0
		tt.Advance(mgRollDur)
		// 260ms: ~8 frames at 30 a second, ~3 at 10; 31 at 120 Hz.
		limit := 10
		if !focused {
			limit = 4
		}
		if built < 2 || built > limit {
			t.Errorf("focused %v: the roll built %d frames in %v at 120 Hz, want 2..%d", focused, built, mgRollDur, limit)
		}
		tt.Advance(time.Second)
		built = 0
		tt.Advance(time.Second)
		if built != 0 {
			t.Errorf("focused %v: settled, it still built %d frames a second", focused, built)
		}
	}
}

func TestMsgElapsed(t *testing.T) {
	for d, want := range map[time.Duration]string{
		0: "0s", 12 * time.Second: "12s", 65 * time.Second: "1m 05s", 3720 * time.Second: "1h 02m",
	} {
		if got := msgElapsed(d); got != want {
			t.Errorf("msgElapsed(%v) = %q, want %q", d, got, want)
		}
	}
}
