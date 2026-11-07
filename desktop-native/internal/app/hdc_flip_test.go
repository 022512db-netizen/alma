package app

import (
	"math"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// TestHdcFlipFrames checks the lists' layout animation frame by frame
// against framer's layout on SPRING: a row leaving (popLayout) and one
// coming in the middle, in a list that grows downward and in one that
// stands on its bottom. A row that comes is laid out unseen for one frame
// first, then the rows it pushes glide from where they stood.
func TestHdcFlipFrames(t *testing.T) {
	for _, end := range []bool{false, true} {
		keys := []string{"a", "b", "c"}
		var held []string   // every key held, in order
		var shown time.Time // the last frame's time: a timer's frame is off the 16ms beat
		view := func(c *ui.Context) {
			shown = c.Now()
			host := ui.Column(c.Key("host")).Width(200).Height(300).Gap(10).Background(ui.RGB(255, 255, 255))
			if end {
				host.Justify(ui.End)
			}
			kept := hdcKeepOn(c, host, keys, func(s string) string { return s }, hdcLeaveD)
			in := []string{}
			for _, k := range kept {
				if !k.Leaving {
					in = append(in, k.Key)
				}
			}
			flip := hdcFlipOn(c, host, in, end)
			host.Children(func() {
				for _, k := range kept {
					e := ui.Box(c.Key(k.Key)).FillWidth().Height(40).Background(ui.RGB(0, 0, 0)).Label(k.Key)
					if flip.Held(k.Key) {
						held = append(held, k.Key)
					}
					hdcMoPlay(e, hdcMoItem, k.Leaving, flip.Held(k.Key), true)
					if k.Leaving {
						hdcPopOut(e, host, true)
					} else {
						flip.Item(e, k.Key, false, 10)
					}
				}
			})
			flip.Done()
		}
		tt := ui.NewTester(view, 200, 300)
		tt.SetRefreshRate(62.5)
		tt.Frame()
		tt.Advance(time.Second)
		y := func(k string) float64 {
			r, ok := tt.Find(k)
			if !ok {
				t.Fatalf("end=%v: %q not shown", end, k)
			}
			return float64(r.Y + r.H/2)
		}
		at0 := map[string]float64{"a": y("a"), "b": y("b"), "c": y("c")}

		// b leaves: out of the flow at once; in a downward list c comes up
		// by b's slot, in a standing one a comes down by it.
		keys = []string{"a", "c"}
		tt.Frame()
		mover, other := "c", "a"
		if end {
			mover, other = "a", "c"
		}
		from := at0[mover]
		tt.Advance(time.Second)
		to := y(mover)
		if math.Abs(math.Abs(to-from)-50) > .01 || y(other) != at0[other] {
			t.Fatalf("end=%v: after b left, %s %.1f→%.1f and %s %.1f→%.1f; want a 50 move and the other kept", end, mover, from, to, other, at0[other], y(other))
		}
		keys = []string{"a", "b", "c"}
		tt.Frame()
		tt.Advance(time.Second)
		keys = []string{"a", "c"}
		tt.Frame()
		left := tt.Now()
		for i := 1; i <= 24; i++ {
			tt.Advance(16 * time.Millisecond)
			at := shown.Sub(left)
			want := to + (from-to)*(1-fmSpring(350*time.Millisecond, 0, at))
			if got := y(mover); math.Abs(got-want) > .15 {
				t.Errorf("end=%v: b leaving, %s at %v: %.2f, framer %.2f", end, mover, at, got, want)
			}
		}
		tt.Advance(time.Second)

		// b comes back between them: measured unseen for a frame, then in,
		// and the row it pushes glides by its slot from where it stood.
		pushed := "c"
		if end {
			pushed = "a"
		}
		was := y(pushed)
		held = nil
		keys = []string{"a", "b", "c"}
		// The tester runs the frames asked for at once, with its clock
		// standing: the one measuring b, then the one putting it in.
		tt.Frame()
		if !slices.Equal(held, []string{"b"}) {
			t.Fatalf("end=%v: b came in at once, want it held a frame (held %v)", end, held)
		}
		start := tt.Now()
		dest := was + 50
		if end {
			dest = was - 50
		}
		for i := 1; i <= 24; i++ {
			tt.Advance(16 * time.Millisecond)
			at := shown.Sub(start)
			want := dest + (was-dest)*(1-fmSpring(350*time.Millisecond, 0, at))
			if got := y(pushed); math.Abs(got-want) > .15 {
				t.Errorf("end=%v: b coming, %s at %v: %.2f, framer %.2f", end, pushed, at, got, want)
			}
		}
	}
}
