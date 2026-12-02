//go:build e2e

package app

import (
	"os"
	"testing"
	"time"
)

// TestE2ESbBarClick: a click on the sidebar's scroll bar scrolls the list
// to where it was clicked, in Simple and Project modes, without opening
// or arming the row under it; the thumb still drags ("桌面端这地方的交互不
// 应该是长按，而是点击").
func TestE2ESbBarClick(t *testing.T) {
	x := sbmoE2E(t)
	modes := []string{"simple", "project"}
	if m := os.Getenv("SBBAR_MODE"); m != "" {
		modes = []string{m}
	}
	mo := &x.a.sb.mo
	for _, mode := range modes {
		x.setMode(mode, nil)
		x.a.navigate("")
		x.reset()
		sc := &mo.simpleScroll
		y, high := float32(640), float32(300)
		if mode == "project" {
			// Its seed fills the window's height: a shorter window
			// gives the list somewhere to scroll.
			sc = &mo.projScroll
			x.tt.SetSize(1280, 480)
			y, high = 380, 270
		}
		x.wait(300 * time.Millisecond)
		t.Logf("%s: the list scrolls %v (Y %v)", mode, sc.MaxY, sc.Y)
		// The bar's lane: probe the sidebar's right edge, in 1-DIP steps,
		// for where a click scrolls; every one that does must leave the
		// rows alone.
		var hits []float32
		for bx := float32(230); bx <= 300; bx++ {
			sc.Y = 0
			x.a.armedDelete = ""
			x.wait(150 * time.Millisecond)
			x.tt.Move(bx, y)
			x.wait(150 * time.Millisecond)
			x.tt.ClickAt(bx, y)
			x.wait(150 * time.Millisecond)
			route, armed := x.a.cvRoute(), x.a.armedDelete
			if sc.Y > 0 {
				hits = append(hits, bx)
				if route != "" || armed != "" {
					t.Errorf("%s: the click at x=%v scrolled to %v and also opened %q / armed %q", mode, bx, sc.Y, route, armed)
				}
			}
			if route != "" {
				x.a.navigate("")
			}
		}
		t.Logf("%s: a click scrolls at x=%v", mode, hits)
		if len(hits) < 4 {
			t.Fatalf("%s: a click on the scroll bar scrolls at %v only, want its lane (6 DIPs and more)", mode, hits)
		}
		lane := hits[len(hits)/2]

		// The click lands the thumb's middle under the pointer: a click
		// low on the track scrolls further than one high on it.
		sc.Y = 0
		x.wait(150 * time.Millisecond)
		x.tt.Move(lane, high)
		x.wait(150 * time.Millisecond)
		x.tt.ClickAt(lane, high)
		x.wait(150 * time.Millisecond)
		atHigh := sc.Y
		sc.Y = 0
		x.wait(150 * time.Millisecond)
		x.tt.Move(lane, y)
		x.wait(150 * time.Millisecond)
		x.tt.ClickAt(lane, y)
		x.wait(150 * time.Millisecond)
		low := sc.Y
		t.Logf("%s: lane x=%v, a click at y=%v → %v, at y=%v → %v", mode, lane, high, atHigh, y, low)
		if !(low > atHigh) {
			t.Fatalf("%s: a click lower on the bar did not scroll further (%v vs %v)", mode, low, atHigh)
		}
		// The row's × under the bar neither lights up nor says Delete:
		// a click there goes to the bar.
		x.wait(1200 * time.Millisecond)
		if x.tt.HasText("Delete") {
			t.Errorf("%s: with the pointer on the bar, the × under it shows its tooltip", mode)
		}
		x.shot("sb-bar-click-" + mode)

		// The thumb, now under the pointer, still drags: up 100 DIPs.
		from := sc.Y
		x.tt.Press(lane, y)
		for i := 1; i <= 10; i++ {
			x.tt.Move(lane, y-float32(i)*10)
			x.step(16 * time.Millisecond)
		}
		x.tt.Release(lane, y-100)
		x.wait(150 * time.Millisecond)
		t.Logf("%s: dragging the thumb up 100 → %v (from %v)", mode, sc.Y, from)
		if !(sc.Y < from) || x.a.cvRoute() != "" {
			t.Fatalf("%s: dragging the thumb up: %v → %v, route %q", mode, from, sc.Y, x.a.cvRoute())
		}
		sc.Y = 0
		x.tt.SetSize(1280, 820)
		x.tt.Move(700, 400)
		x.wait(300 * time.Millisecond)
	}
}
