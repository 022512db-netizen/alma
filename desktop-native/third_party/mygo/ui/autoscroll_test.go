package ui

import (
	"testing"
	"time"
)

// autoscrollTester shows a 300 DIPs tall scroll container of 3000 DIPs of
// content, with what extra builds at its top.
func autoscrollTester(ss *ScrollState, extra func(c *Context)) *Tester {
	tt := NewTester(func(c *Context) {
		Scroll(c.Key("s")).TrackScroll(ss).Width(400).Height(300).Children(func() {
			if extra != nil {
				extra(c)
			}
			Box(c.Key("tall")).Height(3000).FillWidth()
		})
	}, 400, 300)
	tt.Frame()
	return tt
}

// Holding the middle button and moving down scrolls down, faster farther
// from where it went down; letting go stops it.
func TestAutoscrollHold(t *testing.T) {
	var ss ScrollState
	tt := autoscrollTester(&ss, nil)
	tt.MiddlePress(200, 100)
	if tt.rt.auto.id == 0 {
		t.Fatal("a middle press over a scroll container did not start autoscroll")
	}
	if tt.rt.cursor != CursorResizeNS {
		t.Fatalf("cursor %v, want the vertical arrows", tt.rt.cursor)
	}
	tt.Move(200, 105) // inside the dead zone
	tt.Advance(300 * time.Millisecond)
	if ss.Y != 0 {
		t.Fatalf("scrolled to %v with the pointer resting by the origin", ss.Y)
	}
	tt.Move(200, 150)
	tt.Advance(500 * time.Millisecond)
	near := ss.Y
	if near < 50 {
		t.Fatalf("scrolled only to %v in half a second, 50 DIPs below the origin", near)
	}
	tt.Move(200, 290)
	tt.Advance(500 * time.Millisecond)
	if far := ss.Y - near; far < 3*near {
		t.Fatalf("190 DIPs below the origin scrolled %v in half a second, near it %v", far, near)
	}
	tt.MiddleRelease(200, 290)
	if tt.rt.auto.id != 0 {
		t.Fatal("letting go of a press that moved did not stop autoscroll")
	}
	stop := ss.Y
	tt.Advance(300 * time.Millisecond)
	if ss.Y != stop {
		t.Fatalf("scrolled on to %v after the button was let go at %v", ss.Y, stop)
	}
	if tt.rt.cursor == CursorResizeNS {
		t.Fatal("the autoscroll cursor stayed")
	}
}

// A middle click that doesn't move leaves autoscroll on without the
// button, until a press, which does nothing else, or Escape.
func TestAutoscrollSticky(t *testing.T) {
	var ss ScrollState
	clicks := 0
	tt := autoscrollTester(&ss, func(c *Context) {
		if Button(c, "Go").Clicked() {
			clicks++
		}
	})
	tt.MiddleClickAt(200, 150)
	if tt.rt.auto.id == 0 || !tt.rt.auto.sticky {
		t.Fatal("a middle click did not leave autoscroll on")
	}
	tt.Move(200, 250)
	tt.Advance(300 * time.Millisecond)
	if ss.Y == 0 {
		t.Fatal("moving the pointer down did not scroll")
	}
	tt.Move(200, 150)
	tt.Advance(100 * time.Millisecond)
	at := ss.Y
	tt.Key(0, KeyEscape)
	if tt.rt.auto.id != 0 {
		t.Fatal("Escape did not stop autoscroll")
	}
	tt.Move(200, 290)
	tt.Advance(300 * time.Millisecond)
	if ss.Y != at {
		t.Fatalf("scrolled from %v to %v after Escape", at, ss.Y)
	}

	// A press ends it, and clicks nothing.
	ss.Y = 0
	tt.Frame()
	tt.MiddleClickAt(200, 150)
	if tt.rt.auto.id == 0 {
		t.Fatal("a second middle click did not start autoscroll")
	}
	x, y, err := tt.targetCenter("Go")
	if err != nil {
		t.Fatal(err)
	}
	tt.ClickAt(x, y)
	if tt.rt.auto.id != 0 {
		t.Fatal("a click did not stop autoscroll")
	}
	if clicks != 0 {
		t.Fatal("the click that stopped autoscroll clicked the button")
	}
	tt.ClickAt(x, y)
	if clicks != 1 {
		t.Fatal("the next click did not click the button")
	}
}

// The wheel takes over from autoscroll.
func TestAutoscrollWheelStops(t *testing.T) {
	var ss ScrollState
	tt := autoscrollTester(&ss, nil)
	tt.MiddleClickAt(200, 150)
	tt.Wheel(200, 150, 0, 40)
	if tt.rt.auto.id != 0 {
		t.Fatal("the wheel did not stop autoscroll")
	}
}

// What takes the middle button of its own comes first: an element reading
// MiddleClicked (a tab closing), a link, and an element handling its
// input that takes the press.
func TestAutoscrollYields(t *testing.T) {
	var ss ScrollState
	middle, handled := 0, 0
	tt := autoscrollTester(&ss, func(c *Context) {
		if Box(c.Key("tab")).Height(40).FillWidth().MiddleClicked() {
			middle++
		}
		Box(c.Key("link")).Height(40).FillWidth().LinkTarget("https://example.com")
		Box(c.Key("pad")).Height(40).FillWidth().HandleInput(func(ev InputEvent) bool {
			if ev.Kind == InputPointerDown && ev.Button == 2 {
				handled++
				return true
			}
			return false
		})
	})
	tt.Frame()
	for _, y := range []float32{20, 60, 100} {
		tt.MiddleClickAt(200, y)
		if tt.rt.auto.id != 0 {
			t.Fatalf("a middle click at y %v started autoscroll", y)
		}
	}
	if middle != 1 {
		t.Fatalf("MiddleClicked reported %d clicks, want 1", middle)
	}
	if handled != 1 {
		t.Fatalf("the handler took %d middle presses, want 1", handled)
	}
	tt.MiddleClickAt(200, 200)
	if tt.rt.auto.id == 0 {
		t.Fatal("a middle click on the content around them did not start autoscroll")
	}
}

// Over what doesn't scroll a middle click is a click as before.
func TestAutoscrollNothingToScroll(t *testing.T) {
	clicks := 0
	tt := NewTester(func(c *Context) {
		Scroll(c.Key("s")).Width(400).Height(300).Children(func() {
			if Button(c, "Go").Clicked() {
				clicks++
			}
		})
	}, 400, 300)
	tt.Frame()
	tt.MiddleClickAt(200, 200)
	if tt.rt.auto.id != 0 {
		t.Fatal("autoscroll started where nothing scrolls")
	}
	if err := tt.Click("Go"); err != nil {
		t.Fatal(err)
	}
	if clicks != 1 {
		t.Fatal("the click after a middle click did not click")
	}
}

// Autoscrolling up a list following its end lets go of the end, and an
// app keeping a view at its end sees it as a wheel going up (WheelingUp).
func TestAutoscrollUpLeavesEnd(t *testing.T) {
	var ls ListState
	ls.FollowEnd = true
	tt := NewTester(func(c *Context) {
		List(c.Key("l"), &ls, 100, func(i int) {
			Box(c.Key(i)).Height(40).FillWidth()
		}).Width(400).Height(300)
	}, 400, 300)
	for i := 0; i < 3; i++ {
		tt.Frame()
	}
	if !ls.AtEnd() {
		t.Fatal("not at the end to begin with")
	}
	tt.MiddleClickAt(200, 200)
	tt.Move(200, 100)
	tt.Advance(300 * time.Millisecond)
	tt.MiddleClickAt(200, 100) // stops it
	tt.Frame()
	if ls.AtEnd() {
		t.Fatal("autoscrolling up kept the end")
	}

	var ss ScrollState
	sawUp, sawMoving := false, false
	tt = NewTester(func(c *Context) {
		if ss.WheelingUp(c) {
			sawUp = true
		}
		if ss.Wheeling(c) {
			sawMoving = true
		}
		Scroll(c.Key("s")).TrackScroll(&ss).Width(400).Height(300).Children(func() {
			Box(c.Key("tall")).Height(3000).FillWidth()
		})
	}, 400, 300)
	ss.Y = 1000
	tt.Frame()
	tt.Frame()
	tt.MiddleClickAt(200, 200)
	tt.Move(200, 60)
	tt.Advance(200 * time.Millisecond)
	if ss.Y >= 1000 {
		t.Fatalf("moving up did not scroll up: %v", ss.Y)
	}
	if !sawUp || !sawMoving {
		t.Fatalf("WheelingUp %v, Wheeling %v while autoscroll went up", sawUp, sawMoving)
	}
}

// The marker paints at the origin while autoscroll goes on.
func TestAutoscrollMarker(t *testing.T) {
	var ss ScrollState
	tt := autoscrollTester(&ss, nil)
	before := tt.Image().RGBAAt(200, 150)
	tt.MiddleClickAt(200, 150)
	tt.Frame()
	// The edge of the disc is a hairline of the theme's border.
	edge := tt.Image().RGBAAt(200, 150-autoscrollMarker+4) // the up arrow
	if edge == before {
		t.Fatal("no marker painted at the origin")
	}
	tt.Key(0, KeyEscape)
	tt.Frame()
	if after := tt.Image().RGBAAt(200, 150-autoscrollMarker+4); after != before {
		t.Fatal("the marker stayed after autoscroll stopped")
	}
}
