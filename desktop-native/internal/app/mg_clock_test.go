package app

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func mgShot(tt *ui.Tester) []byte {
	var b bytes.Buffer
	_ = png.Encode(&b, tt.Image())
	return b.Bytes()
}

// At rest a clock is what mgRoll draws of its reading, in every shape the
// stopwatch and the activity clock take.
func TestMgClockAtRestIsMgRoll(t *testing.T) {
	for _, tc := range []struct {
		format func(time.Duration) string
		next   func(time.Duration) time.Duration
		d      time.Duration
	}{
		{hdcStopwatch, hdcStopwatchNext, 7 * time.Second},
		{hdcStopwatch, hdcStopwatchNext, 754 * time.Second},
		{hdcStopwatch, hdcStopwatchNext, 3*time.Hour + 4*time.Second},
		{msgElapsed, msgElapsedNext, 3 * time.Second},
		{msgElapsed, msgElapsedNext, 48 * time.Second},
		{msgElapsed, msgElapsedNext, 65 * time.Second},
		{msgElapsed, msgElapsedNext, 3720 * time.Second},
	} {
		var since time.Time
		clock := ui.NewTester(func(c *ui.Context) {
			if since.IsZero() {
				since = c.Now().Add(-tc.d - 300*time.Millisecond)
			}
			ui.Box(c).Size(120, 30).Background(ui.Hex("#ffffff")).Padding(4).Children(func() {
				mgClock(c, "n", since, tc.format, tc.next, 12, 1.4, ui.Hex("#1c1c21"))
			})
		}, 120, 30)
		roll := ui.NewTester(func(c *ui.Context) {
			ui.Box(c).Size(120, 30).Background(ui.Hex("#ffffff")).Padding(4).Children(func() {
				mgRoll(c, "n", tc.format(tc.d), 12, 1.4, ui.Hex("#1c1c21"))
			})
		}, 120, 30)
		clock.Frame()
		roll.Frame()
		if !bytes.Equal(mgShot(clock), mgShot(roll)) {
			t.Errorf("%q: the clock at rest is not mgRoll's: ink %v vs %v", tc.format(tc.d), mgInk(clock), mgInk(roll))
		}
	}
}

// Each second the clock paints its next reading, rolling, without the view
// being built; it is built only when the reading takes another shape, and
// then it reads as a fresh one does.
func TestMgClockTicksWithoutBuilding(t *testing.T) {
	built := 0
	var since time.Time
	tt := ui.NewTester(func(c *ui.Context) {
		built++
		if since.IsZero() {
			since = c.Now().Add(-5*time.Second - 500*time.Millisecond)
		}
		ui.Box(c).Size(120, 30).Background(ui.Hex("#ffffff")).Padding(4).Children(func() {
			mgClock(c, "n", since, msgElapsed, msgElapsedNext, 12, 1.4, ui.Hex("#1c1c21"))
		})
	}, 120, 30)
	tt.Frame()
	built = 0
	prev := mgShot(tt)
	for i := 0; i < 3; i++ { // 6s, 7s, 8s
		tt.Advance(time.Second)
		cur := mgShot(tt)
		if bytes.Equal(cur, prev) {
			t.Fatalf("second %d: the clock did not move", i+1)
		}
		prev = cur
	}
	if built != 0 {
		t.Fatalf("ticking, the view was built %d times, want none", built)
	}
	tt.Advance(2 * time.Second) // past 10s: "9s" → "10s", another shape
	if built == 0 {
		t.Fatal("at another shape the view was not built")
	}
	tt.Advance(time.Second) // 11.5s, settled
	got := mgShot(tt)
	fresh := ui.NewTester(func(c *ui.Context) {
		ui.Box(c).Size(120, 30).Background(ui.Hex("#ffffff")).Padding(4).Children(func() {
			mgRoll(c, "n", "11s", 12, 1.4, ui.Hex("#1c1c21"))
		})
	}, 120, 30)
	fresh.Frame()
	if !bytes.Equal(got, mgShot(fresh)) {
		t.Fatal("after ticking the clock is not what a fresh draw of its reading shows")
	}
}

// While assistive technology reads the window the clock is built each
// second, so the value it reads is the one shown.
func TestMgClockAccessibleBuildsEachSecond(t *testing.T) {
	built := 0
	var since time.Time
	tt := ui.NewTester(func(c *ui.Context) {
		built++
		if since.IsZero() {
			since = c.Now().Add(-20*time.Second - 500*time.Millisecond)
		}
		ui.Box(c).Size(120, 30).Children(func() {
			mgClock(c, "n", since, msgElapsed, msgElapsedNext, 12, 1.4, ui.Hex("#1c1c21"))
		})
	}, 120, 30)
	tt.SetAccessibility(true)
	tt.Frame()
	built = 0
	tt.Advance(3 * time.Second)
	if built < 3 {
		t.Fatalf("read by assistive technology, the clock was built %d times in 3s, want one a second", built)
	}
}

func TestClockNext(t *testing.T) {
	for _, tc := range []struct {
		format func(time.Duration) string
		next   func(time.Duration) time.Duration
	}{{hdcStopwatch, hdcStopwatchNext}, {msgElapsed, msgElapsedNext}} {
		for d := time.Duration(0); d < 40*time.Hour; d += 997 * time.Millisecond {
			n := tc.next(d)
			if n <= 0 {
				t.Fatalf("%q: no next shape", tc.format(d))
			}
			// The same shape till next says, another one then.
			if shapeOf(tc.format(d+n-10*time.Millisecond)) != shapeOf(tc.format(d)) {
				t.Fatalf("%q at %v: the shape changed before %v", tc.format(d), d, n)
			}
			if shapeOf(tc.format(d+n)) == shapeOf(tc.format(d)) {
				t.Fatalf("%q at %v: next %v keeps the shape %q", tc.format(d), d, n, tc.format(d+n))
			}
		}
	}
}

func shapeOf(s string) string {
	out := []rune(s)
	for i, r := range out {
		if r >= '0' && r <= '9' {
			out[i] = '0'
		}
	}
	return string(out)
}

// mgInk is where a shot has ink, and how much.
func mgInk(tt *ui.Tester) string {
	img := tt.Image()
	b := img.Bounds()
	box := image.Rectangle{Min: b.Max, Max: b.Min}
	sum := 0
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			c := img.RGBAAt(x, y)
			if c.R < 250 {
				box = box.Union(image.Rect(x, y, x+1, y+1))
				sum += 255 - int(c.R)
			}
		}
	}
	return fmt.Sprintf("%v/%d", box, sum)
}
