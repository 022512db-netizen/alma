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

// The words around a rolling count keep their spaces, the clock's too.
func TestMgRollKeepsSpaces(t *testing.T) {
	const text = "50 out of 100 tasks completed"
	width := func(draw func(c *ui.Context)) float32 {
		tt := ui.NewTester(func(c *ui.Context) {
			ui.Row(c).Size(400, 30).Children(func() { draw(c) })
		}, 400, 30)
		tt.Frame()
		r, ok := tt.Find(text)
		if !ok {
			t.Fatalf("no %q in %q", text, tt.Texts())
		}
		return r.W
	}
	fg := ui.Hex("#1c1c21")
	plain := width(func(c *ui.Context) {
		ui.Text(c, text).FontSize(14).LineHeight(1.4).FontFeatures("tnum").TextColor(fg)
	})
	for name, draw := range map[string]func(c *ui.Context){
		"mgRoll": func(c *ui.Context) { mgRoll(c, "n", text, 14, 1.4, fg) },
		"mgClock": func(c *ui.Context) {
			mgClock(c, "n", c.Now(), func(time.Duration) string { return text }, func(time.Duration) time.Duration { return 0 }, 14, 1.4, fg)
		},
	} {
		if w := width(draw); w < plain-6 || w > plain+6 {
			t.Errorf("%s is %.1f wide, the plain text %.1f", name, w, plain)
		}
	}
}

// While it rolls, only the number paints again, on the endless
// animations' grid (30 a second, 10 behind another app): the view is not
// built for it. Its clock ticks for as long as an agent works, and a frame
// built for each step of the roll rebuilt the whole window.
func TestMgRollPaintsWithoutBuilding(t *testing.T) {
	for _, focused := range []bool{true, false} {
		text := "9s"
		built := 0
		tt := ui.NewTester(func(c *ui.Context) {
			built++
			ui.Box(c).Size(80, 30).Background(ui.Hex("#ffffff")).Children(func() { mgRoll(c, "n", text, 14, 1.4, ui.Hex("#1c1c21")) })
		}, 80, 30)
		tt.SetRefreshRate(120)
		tt.SetFocused(focused)
		tt.Frame()
		text = "10s"
		tt.Frame()
		built = 0
		var shots [][]byte
		for i := 0; i < 2; i++ { // more than a tick apart, 10 a second behind another app
			tt.Advance(110 * time.Millisecond)
			var b bytes.Buffer
			_ = png.Encode(&b, tt.Image())
			shots = append(shots, b.Bytes())
		}
		if bytes.Equal(shots[0], shots[1]) {
			t.Errorf("focused %v: the number did not move as the roll painted", focused)
		}
		tt.Advance(mgRollDur)
		if built != 0 {
			t.Errorf("focused %v: the roll built %d frames, want none", focused, built)
		}
		var a, b bytes.Buffer
		_ = png.Encode(&a, tt.Image())
		tt.Advance(time.Second)
		_ = png.Encode(&b, tt.Image())
		if tt.FramePending() || !bytes.Equal(a.Bytes(), b.Bytes()) {
			t.Errorf("focused %v: settled, it still moves", focused)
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
