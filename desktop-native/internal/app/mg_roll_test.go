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

func TestMsgElapsed(t *testing.T) {
	for d, want := range map[time.Duration]string{
		0: "0s", 12 * time.Second: "12s", 65 * time.Second: "1m 05s", 3720 * time.Second: "1h 02m",
	} {
		if got := msgElapsed(d); got != want {
			t.Errorf("msgElapsed(%v) = %q, want %q", d, got, want)
		}
	}
}
